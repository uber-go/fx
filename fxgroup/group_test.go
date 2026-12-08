// Copyright (c) 2026 Uber Technologies, Inc.
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
// THE SOFTWARE.

package fxgroup_test

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxgroup"
	"go.uber.org/fx/fxtest"
)

type handler interface{ Name() string }

type namedHandler string

func (h namedHandler) Name() string { return string(h) }

func newA() handler             { return namedHandler("a") }
func newB() handler             { return namedHandler("b") }
func newConcrete() namedHandler { return namedHandler("concrete") }
func newPointer() *namedHandler {
	h := namedHandler("pointer")
	return &h
}

// collect runs an app built from opts and returns the names of the values in
// the handlers group, sorted.
func collect(t *testing.T, group fxgroup.Group[handler], opts ...fx.Option) []string {
	t.Helper()
	var names []string
	app := fxtest.New(t, append(opts,
		fx.NopLogger,
		fx.Invoke(fx.Annotate(func(hs []handler) {
			for _, h := range hs {
				names = append(names, h.Name())
			}
		}, group.ParamAnnotation())),
	)...)
	app.RequireStart().RequireStop()
	sort.Strings(names)
	return names
}

func newErr(t *testing.T, opts ...fx.Option) error {
	t.Helper()
	err := fx.New(append(opts, fx.NopLogger)...).Err()
	require.Error(t, err)
	return err
}

func TestNew(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")
	assert.Equal(t, "handlers", g.Name())
	assert.Equal(t, `group:"handlers"`, g.ResultTag())
	assert.Equal(t, `group:"handlers"`, g.ParamTag())
	assert.Equal(t, `group:"handlers,flatten"`, g.FlattenResultTag())
	assert.Equal(t, `group:"handlers,soft"`, g.SoftParamTag())
}

func TestNewInvalidName(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"", "a,b", `a"b`} {
		assert.Panics(t, func() { fxgroup.New[handler](name) }, "name %q", name)
	}
}

func TestProvide(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")

	tests := []struct {
		desc  string
		ctors []any
		want  []string
	}{
		{desc: "no constructors", ctors: nil, want: nil},
		{desc: "exact type", ctors: []any{newA, newB}, want: []string{"a", "b"}},
		{desc: "concrete type implementing T", ctors: []any{newConcrete, newPointer}, want: []string{"concrete", "pointer"}},
		{
			desc:  "constructor with dependencies",
			ctors: []any{func(s fmt.Stringer) handler { return namedHandler(s.String()) }},
			want:  []string{"dep"},
		},
		{
			desc:  "constructor with error",
			ctors: []any{func() (handler, error) { return namedHandler("e"), nil }},
			want:  []string{"e"},
		},
		{
			desc: "interface implementing T",
			ctors: []any{func() interface {
				handler
				io.Closer
			} {
				return closingHandler{}
			}},
			want: []string{"closing"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()
			got := collect(t, g,
				fx.Supply(fx.Annotate(stringer("dep"), fx.As(new(fmt.Stringer)))),
				g.Provide(tt.ctors...),
			)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestProvideConstructorError(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")
	sentinel := errors.New("great sadness")
	app := fx.New(
		fx.NopLogger,
		g.Provide(func() (handler, error) { return nil, sentinel }),
		fx.Invoke(fx.Annotate(func([]handler) {}, g.ParamAnnotation())),
	)
	assert.ErrorIs(t, app.Err(), sentinel)
}

func TestProvideInvalidConstructor(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")
	stringGroup := fxgroup.New[[]string]("strings")

	type stringSlice []string

	tests := []struct {
		desc    string
		opt     fx.Option
		wantErr []string
	}{
		{
			desc:    "wrong type",
			opt:     g.Provide(func() string { return "" }),
			wantErr: []string{"returns string, which is not assignable to fxgroup_test.handler", `group "handlers"`},
		},
		{
			desc:    "assignable but not identical",
			opt:     stringGroup.Provide(func() stringSlice { return nil }),
			wantErr: []string{"which is not []string", "match types exactly"},
		},
		{
			desc:    "not a function",
			opt:     g.Provide(namedHandler("x")),
			wantErr: []string{"must be a function", "ResultAnnotation"},
		},
		{
			desc:    "already annotated",
			opt:     g.Provide(fx.Annotate(newA, fx.ResultTags(`name:"a"`))),
			wantErr: []string{"must be a function", "ResultAnnotation"},
		},
		{
			desc:    "nil",
			opt:     g.Provide(nil),
			wantErr: []string{"nil constructor"},
		},
		{
			desc:    "no results",
			opt:     g.Provide(func() {}),
			wantErr: []string{"must return a single fxgroup_test.handler"},
		},
		{
			desc:    "only an error",
			opt:     g.Provide(func() error { return nil }),
			wantErr: []string{"must return a single"},
		},
		{
			desc:    "second result is not an error",
			opt:     g.Provide(func() (handler, string) { return nil, "" }),
			wantErr: []string{"must return a single"},
		},
		{
			desc:    "valid constructor before invalid one",
			opt:     g.Provide(newA, func() int { return 0 }),
			wantErr: []string{"returns int"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()
			err := newErr(t, tt.opt)
			for _, want := range tt.wantErr {
				assert.ErrorContains(t, err, want)
			}
		})
	}
}

func TestProvideErrorNamesConstructor(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")
	err := newErr(t, g.Provide(newWrong))
	assert.ErrorContains(t, err, "fxgroup_test.newWrong() returns int")
}

func newWrong() int { return 0 }

func TestSupply(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")
	got := collect(t, g,
		g.Supply(namedHandler("x"), namedHandler("y")),
		g.Provide(newA),
	)
	assert.Equal(t, []string{"a", "x", "y"}, got)
}

func TestZeroValueGroup(t *testing.T) {
	t.Parallel()

	var g fxgroup.Group[handler]
	assert.ErrorContains(t, newErr(t, g.Provide(newA)), "Provide called on a zero-value Group[fxgroup_test.handler]")
	assert.ErrorContains(t, newErr(t, g.Supply(namedHandler("x"))), "Supply called on a zero-value Group")
}

func TestResultAnnotation(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")
	got := collect(t, g,
		fx.Provide(fx.Annotate(
			func(s fmt.Stringer) handler { return namedHandler(s.String()) },
			g.ResultAnnotation(),
		)),
		fx.Supply(fx.Annotate(stringer("annotated"), fx.As(new(fmt.Stringer)))),
	)
	assert.Equal(t, []string{"annotated"}, got)
}

func TestFlatten(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")
	got := collect(t, g,
		fx.Provide(fx.Annotate(
			func() []handler { return []handler{namedHandler("x"), namedHandler("y")} },
			fx.ResultTags(g.FlattenResultTag()),
		)),
	)
	assert.Equal(t, []string{"x", "y"}, got)
}

func TestSoftParam(t *testing.T) {
	t.Parallel()

	g := fxgroup.New[handler]("handlers")
	var soft []handler
	app := fxtest.New(t,
		fx.NopLogger,
		g.Provide(newA),
		fx.Invoke(fx.Annotate(func(hs []handler) { soft = hs }, fx.ParamTags(g.SoftParamTag()))),
	)
	app.RequireStart().RequireStop()
	assert.Empty(t, soft, "soft group must not run constructors")
}

func TestInteropWithHandWrittenTags(t *testing.T) {
	t.Parallel()

	type params struct {
		fx.In

		Handlers []handler `group:"handlers"`
	}
	type result struct {
		fx.Out

		Handler handler `group:"handlers"`
	}

	g := fxgroup.New[handler]("handlers")
	var names []string
	app := fxtest.New(t,
		fx.NopLogger,
		g.Provide(newA),
		fx.Provide(func() result { return result{Handler: namedHandler("tagged")} }),
		fx.Invoke(func(p params) {
			for _, h := range p.Handlers {
				names = append(names, h.Name())
			}
		}),
	)
	app.RequireStart().RequireStop()
	sort.Strings(names)
	assert.Equal(t, []string{"a", "tagged"}, names)
}

func TestSameNameDifferentType(t *testing.T) {
	t.Parallel()

	handlers := fxgroup.New[handler]("shared")
	names := fxgroup.New[string]("shared")

	var gotNames []string
	got := collect(t, handlers,
		handlers.Provide(newA),
		names.Supply("n"),
		fx.Invoke(fx.Annotate(func(ns []string) { gotNames = ns }, names.ParamAnnotation())),
	)
	assert.Equal(t, []string{"a"}, got)
	assert.Equal(t, []string{"n"}, gotNames)
}

type stringer string

func (s stringer) String() string { return string(s) }

type closingHandler struct{}

func (closingHandler) Name() string { return "closing" }
func (closingHandler) Close() error { return nil }

func Example() {
	type Handler interface{ Pattern() string }

	handlers := fxgroup.New[Handler]("handlers")

	app := fx.New(
		fx.NopLogger,
		handlers.Provide(newHello),
		handlers.Supply(staticHandler("/static")),
		fx.Invoke(fx.Annotate(func(hs []Handler) {
			var patterns []string
			for _, h := range hs {
				patterns = append(patterns, h.Pattern())
			}
			sort.Strings(patterns)
			fmt.Println(strings.Join(patterns, " "))
		}, handlers.ParamAnnotation())),
	)
	if err := app.Err(); err != nil {
		fmt.Println(err)
	}
	// Output: /hello /static
}

type staticHandler string

func (h staticHandler) Pattern() string { return string(h) }

type helloHandler struct{}

func (helloHandler) Pattern() string { return "/hello" }

func newHello() *helloHandler { return &helloHandler{} }
