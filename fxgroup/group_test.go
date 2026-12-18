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
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxgroup"
)

func TestNew(t *testing.T) {
	t.Parallel()

	group := fxgroup.New[int]("numbers")
	assert.Equal(t, `group:"numbers"`, group.Tag())
	assert.Equal(t, `group:"numbers,flatten"`, group.FlattenTag())
	for _, name := range []string{"", "a,b", `a"b`} {
		assert.Panics(t, func() { fxgroup.New[int](name) }, "name %q", name)
	}
}

func TestEscapedGroupName(t *testing.T) {
	t.Parallel()

	plain := fxgroup.New[int]("ab")
	escaped := fxgroup.New[int](`a\x62`)
	assert.Equal(t, `group:"a\\x62"`, escaped.Tag())
	assert.Equal(t, `group:"a\\x62,flatten"`, escaped.FlattenTag())

	var got []int
	app := fx.New(
		fx.NopLogger,
		plain.Provide(func() int { return 1 }),
		escaped.Provide(func() int { return 2 }),
		fx.Invoke(fx.Annotate(func(values []int) { got = values }, fx.ParamTags(escaped.Tag()))),
	)
	require.NoError(t, app.Err())
	assert.Equal(t, []int{2}, got)
}

func TestProvideErrors(t *testing.T) {
	t.Parallel()

	var zero fxgroup.Group[int]
	assert.ErrorContains(t, fx.New(fx.NopLogger, zero.Provide()).Err(), "zero-value Group")

	group := fxgroup.New[int]("numbers")
	var ctor func() int
	app := fx.New(fx.NopLogger, group.Provide(func() int { return 1 }, ctor))
	assert.ErrorContains(t, app.Err(), `nil constructor for group "numbers"`)
}

func TestPositionalTags(t *testing.T) {
	t.Parallel()

	first := fxgroup.New[int]("first")
	second := fxgroup.New[int]("second")
	var gotFirst, gotSecond []int
	app := fx.New(
		fx.NopLogger,
		fx.Supply(1),
		fx.Provide(fx.Annotate(
			func(base int) ([]int, []int) { return []int{base, base + 1}, []int{base + 2} },
			fx.ResultTags(first.FlattenTag(), second.FlattenTag()),
		)),
		fx.Invoke(fx.Annotate(
			func(_ int, left, right []int) { gotFirst, gotSecond = left, right },
			fx.ParamTags("", first.Tag(), second.Tag()),
		)),
	)
	require.NoError(t, app.Err())
	assert.ElementsMatch(t, []int{1, 2}, gotFirst)
	assert.Equal(t, []int{3}, gotSecond)
}

func TestSameNameDifferentType(t *testing.T) {
	t.Parallel()

	numbers := fxgroup.New[int]("shared")
	names := fxgroup.New[string]("shared")
	var gotNumbers []int
	var gotNames []string
	app := fx.New(
		fx.NopLogger,
		numbers.Provide(func() int { return 1 }),
		fx.Provide(fx.Annotate(func() string { return "one" }, fx.ResultTags(names.Tag()))),
		fx.Invoke(fx.Annotate(
			func(values []int, labels []string) { gotNumbers, gotNames = values, labels },
			fx.ParamTags(`group:"shared"`, names.Tag()),
		)),
	)
	require.NoError(t, app.Err())
	assert.Equal(t, []int{1}, gotNumbers)
	assert.Equal(t, []string{"one"}, gotNames)
}

func Example() {
	handlers := fxgroup.New[fmt.Stringer]("handlers")
	app := fx.New(
		fx.NopLogger,
		handlers.Provide(
			func() fmt.Stringer { return handler("hello") },
			func() fmt.Stringer { return handler("static") },
		),
		fx.Invoke(fx.Annotate(func(values []fmt.Stringer) {
			var names []string
			for _, value := range values {
				names = append(names, value.String())
			}
			sort.Strings(names)
			fmt.Println(names)
		}, fx.ParamTags(handlers.Tag()))),
	)
	if err := app.Err(); err != nil {
		fmt.Println(err)
	}
	// Output: [hello static]
}

type handler string

func (h handler) String() string { return string(h) }
