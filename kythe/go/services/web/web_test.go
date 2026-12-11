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

package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"
	ftpb "kythe.io/kythe/proto/filetree_go_proto"
)

func TestReadJSONBody_Success(t *testing.T) {
	const prefix, suffix = `{"path":"`, `"}`
	exactLimitPath := strings.Repeat("a", maxJSONBodySize-len(prefix)-len(suffix))

	tests := []struct {
		name string
		body string
		want *ftpb.DirectoryRequest
	}{
		{
			name: "empty_body",
			body: "",
			want: &ftpb.DirectoryRequest{},
		},
		{
			name: "valid_json",
			body: `{"corpus":"kythe","path":"foo/bar"}`,
			want: &ftpb.DirectoryRequest{
				Corpus: "kythe",
				Path:   "foo/bar",
			},
		},
		{
			name: "exact_limit",
			body: prefix + exactLimitPath + suffix,
			want: &ftpb.DirectoryRequest{
				Path: exactLimitPath,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			got := &ftpb.DirectoryRequest{}

			if err := ReadJSONBody(req, got); err != nil {
				t.Fatalf("ReadJSONBody() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("ReadJSONBody() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestReadJSONBody_Error(t *testing.T) {
	tests := []struct {
		name          string
		body          string
		contentLength int64
		wantErrPart   string
		wantRead      int64
	}{
		{
			name:        "invalid_json",
			body:        "{invalid",
			wantErrPart: "syntax error",
			wantRead:    8,
		},
		{
			name:          "oversized_content_length",
			body:          "{}",
			contentLength: maxJSONBodySize + 1,
			wantErrPart:   "request body exceeds",
			wantRead:      0,
		},
		{
			name:          "exceeds_limit_by_one",
			body:          strings.Repeat("a", maxJSONBodySize+1),
			contentLength: -1,
			wantErrPart:   "request body exceeds",
			wantRead:      maxJSONBodySize + 1,
		},
		{
			name:          "stops_reading_past_limit",
			body:          strings.Repeat("a", maxJSONBodySize+1024),
			contentLength: -1,
			wantErrPart:   "request body exceeds",
			wantRead:      maxJSONBodySize + 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := strings.NewReader(tc.body)
			req := httptest.NewRequest(http.MethodPost, "/", r)
			if tc.contentLength != 0 {
				req.ContentLength = tc.contentLength
			}

			err := ReadJSONBody(req, &ftpb.DirectoryRequest{})
			if err == nil {
				t.Fatalf("ReadJSONBody() got nil error, want error containing %q", tc.wantErrPart)
			}
			if !strings.Contains(err.Error(), tc.wantErrPart) {
				t.Errorf("ReadJSONBody() error = %q, want substring %q", err.Error(), tc.wantErrPart)
			}
			if gotRead := r.Size() - int64(r.Len()); gotRead != tc.wantRead {
				t.Errorf("ReadJSONBody() read %d bytes, want %d", gotRead, tc.wantRead)
			}
		})
	}
}
