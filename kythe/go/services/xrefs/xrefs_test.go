/*
 * Copyright 2014 The Kythe Authors. All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package xrefs

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kythe.io/kythe/go/util/schema/facts"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	xpb "kythe.io/kythe/proto/xref_go_proto"
)

func TestFilterRegexp(t *testing.T) {
	tests := []struct {
		filter string
		regexp string
	}{
		{"", ""},

		// Bare glob patterns
		{"?", "[^/]"},
		{"*", "[^/]*"},
		{"**", ".*"},

		// Literal characters
		{facts.NodeKind, facts.NodeKind},
		{`!@#$%^&()-_=+[]{};:'"/<>.,`, regexp.QuoteMeta(`!@#$%^&()-_=+[]{};:'"/<>.,`)},
		{"abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz"},
		{"ABCDEFGHIJKLMNOPQRSTUVWXYZ", "ABCDEFGHIJKLMNOPQRSTUVWXYZ"},

		{"/kythe/*", "/kythe/[^/]*"},
		{"/kythe/**", "/kythe/.*"},
		{"/kythe/***", "/kythe/.*"},
		{"/kythe/****/foo", "/kythe/.*/foo"},
		{"***", ".*"},
		{"****", ".*"},
		{"/array#?", "/array#[^/]"},
		{"/kythe/node?/*/blah/**", "/kythe/node[^/]/[^/]*/blah/.*"},
		{strings.Repeat("?", 2000), strings.Repeat("[^/]", 2000)},
	}

	for _, test := range tests {
		res := filterToRegexp(test.filter)
		if res.String() != test.regexp {
			t.Errorf(" Filter %q; Got %q; Expected regexp %q", test.filter, res, test.regexp)
		}
	}
}

func TestValidateFilters(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		filters []string
		want    codes.Code
	}{
		{
			name:    "nil",
			filters: nil,
			want:    codes.OK,
		},
		{
			name:    "empty",
			filters: []string{},
			want:    codes.OK,
		},
		{
			name:    "exact_max_count",
			filters: slices.Repeat([]string{"/kythe/node/kind"}, MaxFilterCount),
			want:    codes.OK,
		},
		{
			name:    "exact_max_glob",
			filters: []string{strings.Repeat("?", MaxFilterGlobBytes)},
			want:    codes.OK,
		},
		{
			name:    "exact_max_count_and_glob",
			filters: slices.Repeat([]string{strings.Repeat("a", MaxFilterGlobBytes)}, MaxFilterCount),
			want:    codes.OK,
		},
		{
			name:    "too_many_filters",
			filters: slices.Repeat([]string{"/kythe/node/kind"}, MaxFilterCount+1),
			want:    codes.InvalidArgument,
		},
		{
			name:    "glob_exceeds_max_by_one",
			filters: []string{strings.Repeat("?", MaxFilterGlobBytes+1)},
			want:    codes.InvalidArgument,
		},
		{
			name:    "glob_large_payload",
			filters: []string{strings.Repeat("?", 350000)},
			want:    codes.InvalidArgument,
		},
		{
			name:    "later_glob_exceeds_max",
			filters: []string{"/kythe/node/kind", strings.Repeat("?", MaxFilterGlobBytes+1)},
			want:    codes.InvalidArgument,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateFilters(tc.filters)
			if got := status.Code(err); got != tc.want {
				t.Errorf("ValidateFilters() error = %v (code %v), want code %v", err, got, tc.want)
			}
		})
	}
}

type stubXRefsService struct {
	Service
	called bool
}

func (s *stubXRefsService) Decorations(context.Context, *xpb.DecorationsRequest) (*xpb.DecorationsReply, error) {
	s.called = true
	return &xpb.DecorationsReply{}, nil
}

func (s *stubXRefsService) CrossReferences(context.Context, *xpb.CrossReferencesRequest) (*xpb.CrossReferencesReply, error) {
	s.called = true
	return &xpb.CrossReferencesReply{}, nil
}

func (s *stubXRefsService) Documentation(context.Context, *xpb.DocumentationRequest) (*xpb.DocumentationReply, error) {
	s.called = true
	return &xpb.DocumentationReply{}, nil
}

func TestBoundedRequestsDecorations(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		req  *xpb.DecorationsRequest
		want codes.Code
	}{
		{
			name: "valid",
			req:  &xpb.DecorationsRequest{Filter: []string{"/kythe/node/kind"}},
			want: codes.OK,
		},
		{
			name: "nil_request",
			req:  nil,
			want: codes.OK,
		},
		{
			name: "glob_too_large",
			req:  &xpb.DecorationsRequest{Filter: []string{strings.Repeat("?", MaxFilterGlobBytes+1)}},
			want: codes.InvalidArgument,
		},
		{
			name: "too_many_filters",
			req:  &xpb.DecorationsRequest{Filter: slices.Repeat([]string{"/kythe/node/kind"}, MaxFilterCount+1)},
			want: codes.InvalidArgument,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubXRefsService{}
			svc := BoundedRequests{MaxTickets: 1, Service: stub}
			_, err := svc.Decorations(t.Context(), tc.req)
			if got := status.Code(err); got != tc.want {
				t.Errorf("Decorations() error = %v (code %v), want code %v", err, got, tc.want)
			}
			if wantCalled := tc.want == codes.OK; stub.called != wantCalled {
				t.Errorf("backend called = %v, want %v", stub.called, wantCalled)
			}
		})
	}
}

func TestBoundedRequestsCrossReferences(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		req  *xpb.CrossReferencesRequest
		want codes.Code
	}{
		{
			name: "valid",
			req:  &xpb.CrossReferencesRequest{Ticket: []string{"kythe:#a"}, Filter: []string{"/kythe/node/kind"}},
			want: codes.OK,
		},
		{
			name: "too_many_tickets",
			req:  &xpb.CrossReferencesRequest{Ticket: []string{"kythe:#a", "kythe:#b"}},
			want: codes.InvalidArgument,
		},
		{
			name: "glob_too_large",
			req:  &xpb.CrossReferencesRequest{Ticket: []string{"kythe:#a"}, Filter: []string{strings.Repeat("?", MaxFilterGlobBytes+1)}},
			want: codes.InvalidArgument,
		},
		{
			name: "too_many_filters",
			req:  &xpb.CrossReferencesRequest{Ticket: []string{"kythe:#a"}, Filter: slices.Repeat([]string{"/kythe/node/kind"}, MaxFilterCount+1)},
			want: codes.InvalidArgument,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubXRefsService{}
			svc := BoundedRequests{MaxTickets: 1, Service: stub}
			_, err := svc.CrossReferences(t.Context(), tc.req)
			if got := status.Code(err); got != tc.want {
				t.Errorf("CrossReferences() error = %v (code %v), want code %v", err, got, tc.want)
			}
			if wantCalled := tc.want == codes.OK; stub.called != wantCalled {
				t.Errorf("backend called = %v, want %v", stub.called, wantCalled)
			}
		})
	}
}

func TestBoundedRequestsDocumentation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		req  *xpb.DocumentationRequest
		want codes.Code
	}{
		{
			name: "valid",
			req:  &xpb.DocumentationRequest{Ticket: []string{"kythe:#a"}, Filter: []string{"/kythe/node/kind"}},
			want: codes.OK,
		},
		{
			name: "too_many_tickets",
			req:  &xpb.DocumentationRequest{Ticket: []string{"kythe:#a", "kythe:#b"}},
			want: codes.InvalidArgument,
		},
		{
			name: "glob_too_large",
			req:  &xpb.DocumentationRequest{Ticket: []string{"kythe:#a"}, Filter: []string{strings.Repeat("?", MaxFilterGlobBytes+1)}},
			want: codes.InvalidArgument,
		},
		{
			name: "too_many_filters",
			req:  &xpb.DocumentationRequest{Ticket: []string{"kythe:#a"}, Filter: slices.Repeat([]string{"/kythe/node/kind"}, MaxFilterCount+1)},
			want: codes.InvalidArgument,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubXRefsService{}
			svc := BoundedRequests{MaxTickets: 1, Service: stub}
			_, err := svc.Documentation(t.Context(), tc.req)
			if got := status.Code(err); got != tc.want {
				t.Errorf("Documentation() error = %v (code %v), want code %v", err, got, tc.want)
			}
			if wantCalled := tc.want == codes.OK; stub.called != wantCalled {
				t.Errorf("backend called = %v, want %v", stub.called, wantCalled)
			}
		})
	}
}
