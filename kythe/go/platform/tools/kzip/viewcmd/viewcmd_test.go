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

package viewcmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	apb "kythe.io/kythe/proto/analysis_go_proto"
)

func TestWriteUnit(t *testing.T) {
	t.Run("valid_filename", func(t *testing.T) {
		extractDir := filepath.Join(t.TempDir(), "extract")
		c := &cmd{
			extractDir: extractDir,
		}

		want := &apb.CompilationUnit{
			OutputKey:        "out.o",
			WorkingDirectory: "/src",
		}

		if err := c.writeUnit("sample-abc123", want); err != nil {
			t.Fatalf("writeUnit returned unexpected error: %v", err)
		}

		unitPath := filepath.Join(extractDir, "sample-abc123.unit")
		data, err := os.ReadFile(unitPath)
		if err != nil {
			t.Fatalf("failed to read unit file %q: %v", unitPath, err)
		}

		var got apb.CompilationUnit
		if err := protojson.Unmarshal(data, &got); err != nil {
			t.Fatalf("protojson.Unmarshal(%q) failed: %v", unitPath, err)
		}
		if !proto.Equal(&got, want) {
			t.Fatalf("unit proto mismatch: got %v, want %v", &got, want)
		}
	})
}

func TestWriteUnitErrors(t *testing.T) {
	pathTests := []struct {
		name string
		base string
	}{
		{
			name: "relative_parent_traversal",
			base: "../escape",
		},
		{
			name: "nested_parent_traversal",
			base: "../../etc/passwd",
		},
		{
			name: "leading_slash",
			base: "/leading-slash",
		},
		{
			name: "subdirectory",
			base: "sub/dir",
		},
		{
			name: "cleanable_parent_segment",
			base: "sub/../nested",
		},
		{
			name: "dot_prefix",
			base: "./dot",
		},
		{
			name: "backslash_separator",
			base: `sub\dir`,
		},
		{
			name: "empty_base",
			base: "",
		},
	}

	for _, tc := range pathTests {
		t.Run(tc.name, func(t *testing.T) {
			extractDir := filepath.Join(t.TempDir(), "extract")
			c := &cmd{
				extractDir: extractDir,
			}

			err := c.writeUnit(tc.base, &apb.CompilationUnit{})
			if err == nil {
				t.Fatalf("writeUnit(%q) returned nil error, want path containment error", tc.base)
			}
			if !strings.Contains(err.Error(), "is not local to the extraction directory") {
				t.Fatalf("writeUnit(%q) returned unexpected error: %v", tc.base, err)
			}
			if _, statErr := os.Stat(extractDir); !os.IsNotExist(statErr) {
				t.Fatalf("writeUnit(%q) created extraction directory before validating filename (stat err: %v)", tc.base, statErr)
			}
		})
	}

	t.Run("symlink_outside_extract_dir", func(t *testing.T) {
		parentDir := t.TempDir()
		extractDir := filepath.Join(parentDir, "extract")
		if err := os.MkdirAll(extractDir, 0750); err != nil {
			t.Fatalf("MkdirAll(%q) failed: %v", extractDir, err)
		}

		outsideTarget := filepath.Join(parentDir, "outside.txt")
		wantContent := []byte("original")
		if err := os.WriteFile(outsideTarget, wantContent, 0644); err != nil {
			t.Fatalf("WriteFile(%q) failed: %v", outsideTarget, err)
		}

		linkPath := filepath.Join(extractDir, "linked.unit")
		if err := os.Symlink(outsideTarget, linkPath); err != nil {
			t.Fatalf("Symlink(%q, %q) failed: %v", outsideTarget, linkPath, err)
		}

		c := &cmd{
			extractDir: extractDir,
		}
		if err := c.writeUnit("linked", &apb.CompilationUnit{OutputKey: "out.o"}); err == nil {
			t.Fatalf("writeUnit returned nil error when target path is a symlink outside extractDir")
		}

		gotContent, err := os.ReadFile(outsideTarget)
		if err != nil {
			t.Fatalf("ReadFile(%q) failed: %v", outsideTarget, err)
		}
		if !bytes.Equal(gotContent, wantContent) {
			t.Fatalf("external symlink target was modified: got %q, want %q", gotContent, wantContent)
		}
	})
}
