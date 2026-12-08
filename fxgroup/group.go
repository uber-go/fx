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

// Package fxgroup provides typed descriptors for Fx value groups.
//
// A [Group] pairs the name of a value group with the type of the values it
// holds, so that producers and consumers share one declaration instead of
// repeating a `group:"..."` struct tag literal. Without it, a mistyped
// group name, or a producer whose result has the wrong type, yields an empty
// or partial group without any error.
//
//	var Handlers = fxgroup.New[Handler]("handlers")
//
//	fx.New(
//		Handlers.Provide(NewA, NewB),
//		Handlers.Supply(staticHandler),
//		fx.Invoke(fx.Annotate(serve, Handlers.ParamAnnotation())),
//	)
//
// Groups are plain Fx value groups: they interoperate with groups produced
// or consumed using hand-written tags. Struct tags must be literals, so
// fields of [fx.In] and [fx.Out] structs cannot reference a Group and keep
// using hand-written tags.
package fxgroup

import (
	"fmt"
	"reflect"
	"strings"

	"go.uber.org/fx"
	"go.uber.org/fx/internal/fxreflect"
)

var _errorType = reflect.TypeOf((*error)(nil)).Elem()

// Group identifies an Fx value group holding values of type T.
// Declare it once with [New] and share it between producers and consumers.
//
// The zero value is not a valid group: [Group.Provide] and [Group.Supply]
// on it fail the application.
type Group[T any] struct {
	name string
}

// New returns a Group with the given name and element type T.
// It panics if name is empty or contains a comma or a double quote,
// which cannot appear in a group name inside a struct tag.
func New[T any](name string) Group[T] {
	if name == "" {
		panic("fxgroup.New: name must not be empty")
	}
	if strings.ContainsAny(name, `,"`) {
		panic(fmt.Sprintf("fxgroup.New: invalid name %q: must not contain ',' or '\"'", name))
	}
	return Group[T]{name: name}
}

// Name returns the name of the group.
func (g Group[T]) Name() string {
	return g.name
}

// Provide registers each constructor as a producer for the group.
//
// Each constructor must be a function that returns a single value, optionally
// followed by an error. It may have any parameters. The returned value must be
// of type T or, if T is an interface, of a type that implements T; in the
// latter case the value is fed into the group as T.
//
// Constructors are checked when Provide is called. A constructor that does not
// satisfy these rules fails the application with an error naming the
// constructor, rather than being silently left out of the group.
//
// To combine group membership with other annotations, use
// [Group.ResultAnnotation] with [fx.Annotate] instead.
func (g Group[T]) Provide(ctors ...any) fx.Option {
	if err := g.validate("Provide"); err != nil {
		return fx.Error(err)
	}
	opts := make([]fx.Option, 0, len(ctors))
	for _, ctor := range ctors {
		anns, err := g.annotationsFor(ctor)
		if err != nil {
			return fx.Error(err)
		}
		opts = append(opts, fx.Provide(fx.Annotate(ctor, anns...)))
	}
	return fx.Options(opts...)
}

// Supply feeds each value into the group as T.
// The element type is checked at compile time.
func (g Group[T]) Supply(values ...T) fx.Option {
	if err := g.validate("Supply"); err != nil {
		return fx.Error(err)
	}
	opts := make([]fx.Option, len(values))
	for i, v := range values {
		opts[i] = fx.Provide(fx.Annotate(func() T { return v }, g.ResultAnnotation()))
	}
	return fx.Options(opts...)
}

// ResultAnnotation returns an [fx.Annotation] that feeds the first result of
// an annotated constructor into the group. It is shorthand for
// fx.ResultTags(g.ResultTag()). Unlike [Group.Provide], it does not check the
// result type.
//
//	fx.Provide(fx.Annotate(NewHandler, handlers.ResultAnnotation(), fx.OnStart(...)))
func (g Group[T]) ResultAnnotation() fx.Annotation {
	return fx.ResultTags(g.ResultTag())
}

// ResultTag returns the struct tag for a result that feeds a single value of
// type T into the group. Use it with [fx.ResultTags].
func (g Group[T]) ResultTag() string {
	return `group:"` + g.name + `"`
}

// FlattenResultTag returns the struct tag for a result of type []T whose
// elements are fed into the group individually, rather than as one value.
// Use it with [fx.ResultTags].
func (g Group[T]) FlattenResultTag() string {
	return `group:"` + g.name + `,flatten"`
}

// ParamAnnotation returns an [fx.Annotation] that fills the first parameter of
// an annotated function, of type []T, with the values of the group. It is
// shorthand for fx.ParamTags(g.ParamTag()).
//
//	fx.Invoke(fx.Annotate(serve, handlers.ParamAnnotation()))
func (g Group[T]) ParamAnnotation() fx.Annotation {
	return fx.ParamTags(g.ParamTag())
}

// ParamTag returns the struct tag for a parameter of type []T that consumes
// the group. Use it with [fx.ParamTags].
func (g Group[T]) ParamTag() string {
	return `group:"` + g.name + `"`
}

// SoftParamTag returns the struct tag for a parameter of type []T that
// consumes the group softly: it receives only values whose constructors run
// for other reasons, and does not cause any constructor to run.
// Use it with [fx.ParamTags].
func (g Group[T]) SoftParamTag() string {
	return `group:"` + g.name + `,soft"`
}

func (g Group[T]) validate(method string) error {
	if g.name == "" {
		return fmt.Errorf("fxgroup: %s called on a zero-value Group[%v]; create groups with fxgroup.New", method, elemType[T]())
	}
	return nil
}

// annotationsFor checks that ctor produces a value that belongs in the group
// and returns the annotations that feed it into the group.
func (g Group[T]) annotationsFor(ctor any) ([]fx.Annotation, error) {
	want := elemType[T]()
	if ctor == nil {
		return nil, fmt.Errorf("fxgroup: nil constructor for group %q", g.name)
	}
	ft := reflect.TypeOf(ctor)
	if ft.Kind() != reflect.Func {
		return nil, fmt.Errorf(
			"fxgroup: constructor for group %q must be a function, got %v; "+
				"to annotate it further, use Group.ResultAnnotation with fx.Annotate",
			g.name, ft)
	}

	name := fxreflect.FuncName(ctor)
	numOut := ft.NumOut()
	if numOut == 0 || numOut > 2 || ft.Out(0) == _errorType || (numOut == 2 && ft.Out(1) != _errorType) {
		return nil, fmt.Errorf(
			"fxgroup: %s must return a single %v, optionally followed by an error (group %q)",
			name, want, g.name)
	}

	got := ft.Out(0)
	switch {
	case got == want:
		return []fx.Annotation{g.ResultAnnotation()}, nil
	case want.Kind() == reflect.Interface && got.Implements(want):
		return []fx.Annotation{g.ResultAnnotation(), fx.As(new(T))}, nil
	case got.AssignableTo(want):
		return nil, fmt.Errorf(
			"fxgroup: %s returns %v, which is not %v (group %q); value groups match types exactly",
			name, got, want, g.name)
	default:
		return nil, fmt.Errorf(
			"fxgroup: %s returns %v, which is not assignable to %v (group %q)",
			name, got, want, g.name)
	}
}

func elemType[T any]() reflect.Type {
	return reflect.TypeOf((*T)(nil)).Elem()
}
