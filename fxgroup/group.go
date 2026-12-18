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
// Share a declaration between producers and consumers to make their
// registrations discoverable by finding references to the same Go symbol.
//
//	var Handlers = fxgroup.New[Handler]("handlers")
//
//	fx.New(
//		Handlers.Provide(NewA, NewB),
//		fx.Invoke(fx.Annotate(serve, fx.ParamTags(Handlers.Tag()))),
//	)
//
// Groups interoperate with hand-written tags. Fields of [fx.In] and [fx.Out]
// structs still require literal tags.
package fxgroup

import (
	"fmt"
	"strconv"
	"strings"

	"go.uber.org/fx"
)

// Group identifies an Fx value group with element type T.
// Create groups with [New]; the zero value is invalid.
type Group[T any] struct {
	name string
}

// New returns a Group with the given name and element type T.
// It panics if name is empty or contains a comma or a double quote.
func New[T any](name string) Group[T] {
	if name == "" {
		panic("fxgroup.New: name must not be empty")
	}
	if strings.ContainsAny(name, `,"`) {
		panic(fmt.Sprintf("fxgroup.New: invalid name %q: must not contain ',' or '\"'", name))
	}
	return Group[T]{name: name}
}

// Tag returns a tag for [fx.ResultTags] on a T result or [fx.ParamTags]
// on a []T parameter. Tags alone do not check the element type.
func (g Group[T]) Tag() string {
	return `group:` + strconv.Quote(g.name)
}

// FlattenTag returns a tag for [fx.ResultTags] that contributes each
// element of a []T result to the group individually.
func (g Group[T]) FlattenTag() string {
	return `group:` + strconv.Quote(g.name+",flatten")
}

// Provide registers constructors with no parameters and a single result
// of exactly type T. The compiler checks the constructor signatures.
//
// For other signatures, use [fx.Annotate] with [fx.ResultTags] and [Group.Tag].
// Use [fx.As] when a concrete result should be provided as an interface.
func (g Group[T]) Provide(ctors ...func() T) fx.Option {
	if g.name == "" {
		return fx.Error(fmt.Errorf("fxgroup: Provide called on a zero-value Group; create groups with fxgroup.New"))
	}
	opts := make([]fx.Option, 0, len(ctors))
	for _, ctor := range ctors {
		if ctor == nil {
			return fx.Error(fmt.Errorf("fxgroup: nil constructor for group %q", g.name))
		}
		opts = append(opts, fx.Provide(fx.Annotate(ctor, fx.ResultTags(g.Tag()))))
	}
	return fx.Options(opts...)
}
