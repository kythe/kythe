/*
 * Copyright 2018 The Kythe Authors. All rights reserved.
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

package riegeli

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

// TODO(schroederc): add more tests once an encoder is available

// TODO(schroederc): test non-proto records support
// TODO(schroederc): test deprecated protobuf "groups" support

func TestBackwardWriter(t *testing.T) {
	pieces := []string{"a", "b", "ccc", "dd", "eee"}

	var w backwardWriter
	var expectedSize int
	for _, p := range pieces {
		w.Push([]byte(p))
		expectedSize += len(p)
		if found := w.Len(); expectedSize != found {
			t.Errorf("Found w.Len() == %d; expected: %d", found, expectedSize)
		}
	}

	foundBytes := make([]byte, expectedSize)

	// Read a partial chunk
	if n, err := w.Read(foundBytes[:2]); err != nil || n != 2 {
		t.Fatalf("Failed to read partial chunk: %d %v", n, err)
	} else if found := w.Len(); found != expectedSize-2 {
		t.Errorf("Expected w.Len() == %d; found: %d", expectedSize-2, found)
	}

	// Read rest
	if n, err := io.ReadFull(&w, foundBytes[2:]); err != nil || n != expectedSize-2 {
		t.Fatalf("Failed to read full buffer: %d %v", n, err)
	} else if found := w.Len(); found != 0 {
		t.Errorf("Expected w.Len() == 0; found: %d", found)
	}

	var expected string
	for i := len(pieces) - 1; i >= 0; i-- {
		expected += pieces[i]
	}
	if found := string(foundBytes); expected != found {
		t.Fatalf("Found %q; expected %q", found, expected)
	}
}

func appendUvarints(vals ...uint64) []byte {
	var out []byte
	var buf [binary.MaxVarintLen64]byte
	for _, v := range vals {
		n := binary.PutUvarint(buf[:], v)
		out = append(out, buf[:n]...)
	}
	return out
}

func compressBlock(t *testing.T, ct CompressionType, data []byte) []byte {
	t.Helper()
	c, err := newCompressor(&WriterOptions{Compression: ct})
	if err != nil {
		t.Fatalf("newCompressor(%v) failed: %v", ct, err)
	}
	if _, err := c.Write(data); err != nil {
		t.Fatalf("compressor.Write failed: %v", err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("compressor.Close failed: %v", err)
	}
	var out bytes.Buffer
	if _, err := c.WriteTo(&out); err != nil {
		t.Fatalf("compressor.WriteTo failed: %v", err)
	}
	return out.Bytes()
}

func buildUncompressedTransposeData(header, buckets, transitions []byte) []byte {
	var buf bytes.Buffer
	buf.WriteByte(byte(noCompression))
	buf.Write(appendUvarints(uint64(len(header))))
	buf.Write(header)
	buf.Write(buckets)
	buf.Write(transitions)
	return buf.Bytes()
}

func buildRiegeliStream(t *testing.T, chunks ...*chunk) []byte {
	t.Helper()
	var buf bytes.Buffer
	bw := &blockWriter{w: &buf}
	if _, err := fileSignatureChunk().WriteTo(bw, bw.pos); err != nil {
		t.Fatalf("writing file signature: %v", err)
	}
	for i, c := range chunks {
		if _, err := c.WriteTo(bw, bw.pos); err != nil {
			t.Fatalf("writing chunk[%d]: %v", i, err)
		}
	}
	return buf.Bytes()
}

func TestTransposedReaderOversizedHeaderStream(t *testing.T) {
	payload := append([]byte{byte(noCompression)}, appendUvarints(1<<34)...)
	tests := []struct {
		name      string
		chunkType chunkType
		numRecs   uint64
	}{
		{name: "file_metadata", chunkType: fileMetadataChunkType, numRecs: 0},
		{name: "transposed_records", chunkType: transposedChunkType, numRecs: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stream := buildRiegeliStream(t, &chunk{
				Header: chunkHeader{
					ChunkType:  tc.chunkType,
					DataSize:   uint64(len(payload)),
					NumRecords: tc.numRecs,
				},
				Data: payload,
			})
			if len(stream) > 128 {
				t.Fatalf("crafted stream len = %d, want <= 128", len(stream))
			}
			rd := NewReader(bytes.NewReader(stream))
			_, err := rd.Next()
			if err == nil {
				t.Fatalf("NewReader(%s).Next() = nil error, want header size error", tc.name)
			}
			if !strings.Contains(err.Error(), "header size") {
				t.Errorf("NewReader(%s).Next() error = %q, want substring %q", tc.name, err.Error(), "header size")
			}
		})
	}
}

func TestTransposedDecoderRejectsInvalidSizes(t *testing.T) {
	nonProtoData := []byte{'x'}
	nonProtoLen := appendUvarints(1 << 34)
	nonProtoBucket := append(append([]byte{}, nonProtoData...), nonProtoLen...)
	delimitedBucket := appendUvarints(1 << 34)
	delimitedTag := uint64((1 << 3) | protoBytesType)

	tests := []struct {
		name    string
		chunk   *chunk
		wantErr string
	}{
		{
			name: "oversized_header_size",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   append([]byte{byte(noCompression)}, appendUvarints(1<<34)...),
			},
			wantErr: "header size",
		},
		{
			name: "truncated_header_size",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   append([]byte{byte(noCompression)}, appendUvarints(10)...),
			},
			wantErr: "header size",
		},
		{
			name: "oversized_num_buckets",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1<<30, 1), nil, nil),
			},
			wantErr: "invalid num_buckets",
		},
		{
			name: "num_buckets_exceeds_header",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(10, 1), nil, nil),
			},
			wantErr: "invalid num_buckets",
		},
		{
			name: "oversized_num_buffers",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1<<30), nil, nil),
			},
			wantErr: "invalid num_buffers",
		},
		{
			name: "num_buffers_exceeds_header",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 10), nil, nil),
			},
			wantErr: "invalid num_buffers",
		},
		{
			name: "oversized_bucket_size",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1, 1<<34), nil, nil),
			},
			wantErr: "exceeds remaining chunk bytes",
		},
		{
			name: "oversized_buffer_size",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1, 1, 1<<34), []byte{0x01}, nil),
			},
			wantErr: "exceeds remaining bucket bytes",
		},
		{
			name: "oversized_num_states",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1, 1, 1, 1<<30), []byte{0x01}, nil),
			},
			wantErr: "invalid num_states",
		},
		{
			name: "zero_num_states",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1, 1, 1, 0), []byte{0x01}, nil),
			},
			wantErr: "invalid num_states",
		},
		{
			name: "next_state_signed_overflow",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					appendUvarints(1, 1, 1, 1, 1, uint64(noOpTag), (1<<63)+1, 0),
					[]byte{0x01}, nil,
				),
			},
			wantErr: "invalid state transition",
		},
		{
			name: "buffer_index_out_of_bounds",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					appendUvarints(1, 1, 1, 1, 1, uint64(nonProtoTag), 0, 5, 0),
					[]byte{0x01}, nil,
				),
			},
			wantErr: "buffer_index",
		},
		{
			name: "initial_state_out_of_bounds",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					appendUvarints(1, 1, 1, 1, 1, uint64(noOpTag), 0, 5),
					[]byte{0x01}, nil,
				),
			},
			wantErr: "invalid initial_state",
		},
		{
			name: "transition_offset_out_of_bounds",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 0},
				Data: buildUncompressedTransposeData(
					appendUvarints(1, 1, 0, 0, 1, uint64(noOpTag), 0, 0),
					nil, []byte{1 << 2},
				),
			},
			wantErr: "invalid transition offset",
		},
		{
			name: "oversized_num_records",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: maxChunkRecords + 1},
				Data: buildUncompressedTransposeData(
					// Implicit self-looping startOfMessageTag (next=1 -> next=0, implicit=true).
					appendUvarints(1, 1, 0, 0, 1, uint64(startOfMessageTag), 1, 0),
					nil, nil,
				),
			},
			wantErr: "exceeds limit",
		},
		{
			name: "mismatching_num_records",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 5},
				Data: buildUncompressedTransposeData(
					appendUvarints(1, 1, 0, 0, 1, uint64(startOfMessageTag), 0, 0),
					nil, nil,
				),
			},
			wantErr: "mismatching number of transposed records",
		},
		{
			name: "too_many_emitted_records",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					appendUvarints(1, 1, 0, 0, 1, uint64(startOfMessageTag), 0, 0),
					nil, []byte{0},
				),
			},
			wantErr: "too many records",
		},
		{
			name: "oversized_non_proto_length",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					appendUvarints(
						1, 2,
						uint64(len(nonProtoBucket)),
						uint64(len(nonProtoData)), uint64(len(nonProtoLen)),
						1,
						uint64(nonProtoTag), 0, 0,
						0,
					),
					nonProtoBucket, nil,
				),
			},
			wantErr: "non-proto record size",
		},
		{
			name: "oversized_delimited_string_size",
			chunk: &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					appendUvarints(
						1, 1,
						uint64(len(delimitedBucket)),
						uint64(len(delimitedBucket)),
						2,
						delimitedTag, uint64(startOfMessageTag),
						3, 1, // state 0 -> implicit state 1 (1+2=3); state 1 -> state 1
						0, // bufferIdx for state 0
						0, // initial state
					),
					delimitedBucket, nil,
				),
			},
			wantErr: "delimited string size",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newTransposedRecordReader(tc.chunk)
			if err == nil {
				t.Fatalf("newTransposedRecordReader(%s) = nil error, want error containing %q", tc.name, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("newTransposedRecordReader(%s) error = %q, want substring %q", tc.name, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestTransposedDecoderMultiBucket(t *testing.T) {
	// Valid multi-bucket chunk: bucket 0 holds non-proto payload for 2 records
	// ("second" then "first" in reverse decoding order), bucket 1 holds their
	// lengths, with an empty buffer placed between them to exercise bucket
	// advancement.
	bucket0 := []byte("secondfirst")
	bucket1 := appendUvarints(6, 5)
	hdr := appendUvarints(
		2, 3, // numBuckets=2, numBuffers=3
		uint64(len(bucket0)), uint64(len(bucket1)),
		uint64(len(bucket0)), 0, uint64(len(bucket1)), // buffer 0 from bucket 0, buffer 1 empty, buffer 2 from bucket 1
		1,                   // numStates=1
		uint64(nonProtoTag), // tag[0]
		0,                   // next[0]=0
		0,                   // bufferIdx[0]=0
		0,                   // initState=0
	)
	c := &chunk{
		Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 2},
		Data:   buildUncompressedTransposeData(hdr, append(bucket0, bucket1...), []byte{0}),
	}
	rr, err := newTransposedRecordReader(c)
	if err != nil {
		t.Fatalf("newTransposedRecordReader(valid multi-bucket) failed: %v", err)
	}
	for i, want := range []string{"first", "second"} {
		got, err := rr.Next()
		if err != nil {
			t.Fatalf("rr.Next() [%d] failed: %v", i, err)
		}
		if string(got) != want {
			t.Errorf("rr.Next() [%d] = %q, want %q", i, string(got), want)
		}
	}
}

func TestTransposedDecoderMultiBucketBudgetOverflow(t *testing.T) {
	// Four Brotli buckets decompressing to 20 MiB each exceed the 64 MiB
	// per-chunk budget while staying tiny on the wire.
	const bucketDecodedSize = 20 << 20
	compressedBucket := compressBlock(t, BrotliCompression(1), make([]byte, bucketDecodedSize))

	hdrRaw := appendUvarints(
		4, 1, // numBuckets=4, numBuffers=1
		uint64(len(compressedBucket)), uint64(len(compressedBucket)), uint64(len(compressedBucket)), uint64(len(compressedBucket)),
		0,
		1,
		uint64(noOpTag),
		0,
		0,
	)
	compressedHdr := compressBlock(t, BrotliCompression(1), hdrRaw)
	compressedTransitions := compressBlock(t, BrotliCompression(1), nil)

	var data bytes.Buffer
	data.WriteByte(byte(brotliCompression))
	data.Write(appendUvarints(uint64(len(compressedHdr))))
	data.Write(compressedHdr)
	for i := 0; i < 4; i++ {
		data.Write(compressedBucket)
	}
	data.Write(compressedTransitions)

	c := &chunk{
		Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
		Data:   data.Bytes(),
	}
	_, err := newTransposedRecordReader(c)
	if err == nil {
		t.Fatalf("newTransposedRecordReader(multi-bucket overflow) = nil error, want budget limit error")
	}
	if !strings.Contains(err.Error(), "exceeds limit") {
		t.Errorf("newTransposedRecordReader(multi-bucket overflow) error = %q, want substring %q", err.Error(), "exceeds limit")
	}
}

func TestDecompressBounds(t *testing.T) {
	tests := []struct {
		name    string
		ct      compressionType
		input   []byte
		maxSize uint64
		wantErr string
	}{
		{
			name:    "brotli_exceeds_max_size",
			ct:      brotliCompression,
			input:   appendUvarints(maxRiegeliAllocBytes + 1),
			maxSize: maxRiegeliAllocBytes,
			wantErr: "exceeds limit",
		},
		{
			name:    "zstd_exceeds_max_size",
			ct:      zstdCompression,
			input:   appendUvarints(maxRiegeliAllocBytes + 1),
			maxSize: maxRiegeliAllocBytes,
			wantErr: "exceeds limit",
		},
		{
			name:    "snappy_exceeds_max_size",
			ct:      snappyCompression,
			input:   appendUvarints(maxRiegeliAllocBytes + 1),
			maxSize: maxRiegeliAllocBytes,
			wantErr: "exceeds limit",
		},
		{
			name:    "brotli_truncated_large_declared_size",
			ct:      brotliCompression,
			input:   append(appendUvarints(maxRiegeliAllocBytes), 0x00),
			maxSize: maxRiegeliAllocBytes,
			wantErr: "",
		},
		{
			name:    "zstd_truncated_large_declared_size",
			ct:      zstdCompression,
			input:   append(appendUvarints(maxRiegeliAllocBytes), 0x00),
			maxSize: maxRiegeliAllocBytes,
			wantErr: "",
		},
		{
			name:    "snappy_internal_length_mismatch",
			ct:      snappyCompression,
			input:   appendUvarints(1, 1<<30),
			maxSize: maxRiegeliAllocBytes,
			wantErr: "does not match declared size",
		},
		{
			name:    "snappy_corrupt_internal_length",
			ct:      snappyCompression,
			input:   appendUvarints(1, 1<<34),
			maxSize: maxRiegeliAllocBytes,
			wantErr: "reading snappy decoded length",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decompress(bytes.NewReader(tc.input), tc.ct, tc.maxSize)
			if err == nil {
				t.Fatalf("decompress(%s) = nil error, want error", tc.name)
			}
			if tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("decompress(%s) error = %q, want substring %q", tc.name, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestReadExact(t *testing.T) {
	got, err := readExact(bytes.NewReader(nil), 0)
	if err != nil || len(got) != 0 {
		t.Fatalf("readExact(empty, 0) = (%q, %v), want (\"\", nil)", got, err)
	}

	got, err = readExact(bytes.NewReader([]byte("hello")), 5)
	if err != nil || string(got) != "hello" {
		t.Fatalf("readExact(\"hello\", 5) = (%q, %v), want (\"hello\", nil)", got, err)
	}

	if _, err := readExact(bytes.NewReader(nil), 4); err != io.EOF {
		t.Errorf("readExact(empty, 4) err = %v, want io.EOF", err)
	}

	if _, err := readExact(bytes.NewReader([]byte("ab")), 4); err != io.ErrUnexpectedEOF {
		t.Errorf("readExact(\"ab\", 4) err = %v, want io.ErrUnexpectedEOF", err)
	}

	if _, err := readExact(bytes.NewReader(nil), maxRiegeliAllocBytes+1); err == nil || !strings.Contains(err.Error(), "exceeds limit") {
		t.Errorf("readExact(empty, max+1) err = %v, want error containing %q", err, "exceeds limit")
	}
}
