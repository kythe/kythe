/*
 * Copyright 2026 The Kythe Authors. All rights reserved.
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

package graph

import (
	"context"
	"slices"
	"strings"
	"testing"

	"kythe.io/kythe/go/services/xrefs"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	gpb "kythe.io/kythe/proto/graph_go_proto"
)

type stubGraphService struct {
	called bool
}

func (s *stubGraphService) Nodes(context.Context, *gpb.NodesRequest) (*gpb.NodesReply, error) {
	s.called = true
	return &gpb.NodesReply{}, nil
}

func (s *stubGraphService) Edges(context.Context, *gpb.EdgesRequest) (*gpb.EdgesReply, error) {
	s.called = true
	return &gpb.EdgesReply{}, nil
}

func TestBoundedRequestsNodes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		req     *gpb.NodesRequest
		wantErr bool
		want    codes.Code
	}{
		{
			name: "valid",
			req:  &gpb.NodesRequest{Ticket: []string{"kythe:#a"}, Filter: []string{"/kythe/node/kind"}},
			want: codes.OK,
		},
		{
			name:    "too_many_tickets",
			req:     &gpb.NodesRequest{Ticket: []string{"kythe:#a", "kythe:#b"}},
			wantErr: true,
		},
		{
			name:    "glob_too_large",
			req:     &gpb.NodesRequest{Ticket: []string{"kythe:#a"}, Filter: []string{strings.Repeat("?", xrefs.MaxFilterGlobBytes+1)}},
			wantErr: true,
			want:    codes.InvalidArgument,
		},
		{
			name:    "too_many_filters",
			req:     &gpb.NodesRequest{Ticket: []string{"kythe:#a"}, Filter: slices.Repeat([]string{"/kythe/node/kind"}, xrefs.MaxFilterCount+1)},
			wantErr: true,
			want:    codes.InvalidArgument,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubGraphService{}
			svc := BoundedRequests{MaxTickets: 1, Service: stub}
			_, err := svc.Nodes(t.Context(), tc.req)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Nodes() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.want != codes.OK {
				if got := status.Code(err); got != tc.want {
					t.Errorf("Nodes() error = %v (code %v), want code %v", err, got, tc.want)
				}
			}
			if wantCalled := !tc.wantErr; stub.called != wantCalled {
				t.Errorf("backend called = %v, want %v", stub.called, wantCalled)
			}
		})
	}
}

func TestBoundedRequestsEdges(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		req     *gpb.EdgesRequest
		wantErr bool
		want    codes.Code
	}{
		{
			name: "valid",
			req:  &gpb.EdgesRequest{Ticket: []string{"kythe:#a"}, Filter: []string{"/kythe/node/kind"}},
			want: codes.OK,
		},
		{
			name:    "too_many_tickets",
			req:     &gpb.EdgesRequest{Ticket: []string{"kythe:#a", "kythe:#b"}},
			wantErr: true,
		},
		{
			name:    "glob_too_large",
			req:     &gpb.EdgesRequest{Ticket: []string{"kythe:#a"}, Filter: []string{strings.Repeat("?", xrefs.MaxFilterGlobBytes+1)}},
			wantErr: true,
			want:    codes.InvalidArgument,
		},
		{
			name:    "too_many_filters",
			req:     &gpb.EdgesRequest{Ticket: []string{"kythe:#a"}, Filter: slices.Repeat([]string{"/kythe/node/kind"}, xrefs.MaxFilterCount+1)},
			wantErr: true,
			want:    codes.InvalidArgument,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubGraphService{}
			svc := BoundedRequests{MaxTickets: 1, Service: stub}
			_, err := svc.Edges(t.Context(), tc.req)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Edges() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.want != codes.OK {
				if got := status.Code(err); got != tc.want {
					t.Errorf("Edges() error = %v (code %v), want code %v", err, got, tc.want)
				}
			}
			if wantCalled := !tc.wantErr; stub.called != wantCalled {
				t.Errorf("backend called = %v, want %v", stub.called, wantCalled)
			}
		})
	}
}
