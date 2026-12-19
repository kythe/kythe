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
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"testing"

	"kythe.io/kythe/go/util/compare"
	"kythe.io/kythe/go/util/log"

	"google.golang.org/protobuf/proto"

	rtpb "kythe.io/kythe/go/util/riegeli/riegeli_test_go_proto"
	rmpb "kythe.io/third_party/riegeli/records_metadata_go_proto"
)

func TestParseOptions(t *testing.T) {
	tests := []string{
		"",
		"default",
		"brotli",
		"brotli:5",
		"transpose",
		"uncompressed",
		"zstd",
		"zstd:5",
		"snappy",
		"brotli,transpose",
		"transpose,uncompressed",
		"brotli:5,transpose",
		"chunk_size:524288",
	}

	for _, test := range tests {
		opts, err := ParseOptions(test)
		if err != nil {
			t.Errorf("ParseOptions error: %v", err)
			continue
		}

		if found := opts.String(); found != test {
			t.Errorf("Expected: %q; found: %q", test, found)
		}
	}
}

func TestWriteEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := NewWriter(&buf, nil).Close(); err != nil {
		t.Fatal(err)
	}

	// The standard Riegeli file header
	expected := []byte{
		0x83, 0xaf, 0x70, 0xd1, 0x0d, 0x88, 0x4a, 0x3f,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x40, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x91, 0xba, 0xc2, 0x3c, 0x92, 0x87, 0xe1, 0xa9,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0xe1, 0x9f, 0x13, 0xc0, 0xe9, 0xb1, 0xc3, 0x72,
		0x73, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	}
	if found := buf.Bytes(); !bytes.Equal(found, expected) {
		t.Errorf("Found: %s; expected: %s", hex.EncodeToString(found), hex.EncodeToString(expected))
	}
}

var testedOptions = []string{
	"default",
	"uncompressed",
	"brotli",
	"zstd",
	"snappy",

	"transpose",
	"uncompressed,transpose",
	"brotli,transpose",
}

func TestReadWriteNonProto(t *testing.T) {
	for _, test := range testedOptions {
		opts, err := ParseOptions(test)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(test, func(t *testing.T) {
			t.Parallel()
			testReadWriteStrings(t, opts)
		})
	}
}

func TestReadWriteProto(t *testing.T) {
	for _, test := range testedOptions {
		opts, err := ParseOptions(test)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(test, func(t *testing.T) {
			t.Parallel()
			testReadWriteProtos(t, opts)
		})
	}
}

func writeStrings(t *testing.T, opts *WriterOptions, n int) *bytes.Buffer {
	var buf bytes.Buffer
	wr := NewWriter(&buf, opts)

	for i := 0; i < n; i++ {
		if err := wr.Put([]byte(fmt.Sprintf("%d", i))); err != nil {
			t.Fatalf("Error Put(%d): %v", i, err)
		}
	}
	if err := wr.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	return &buf
}

func testReadWriteStrings(t *testing.T, opts *WriterOptions) {
	const N = 1e5
	buf := writeStrings(t, opts, N)
	rd := NewReader(bytes.NewReader(buf.Bytes()))
	for i := 0; i < N; i++ {
		rec, err := rd.Next()
		if err != nil {
			t.Fatalf("Read error: %v", err)
		} else if string(rec) != fmt.Sprintf("%d", i) {
			t.Errorf("Found: %s; expected: %d;", hex.EncodeToString(rec), i)
		}
	}
	rec, err := rd.Next()
	if err != io.EOF {
		t.Errorf("Unexpected final Read: %q %v", hex.EncodeToString(rec), err)
	}
}

func writeProtos(t *testing.T, opts *WriterOptions, n int) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	wr := NewWriter(&buf, opts)
	for i := 0; i < n; i++ {
		if err := wr.PutProto(numToProto(i)); err != nil {
			t.Fatalf("Error PutProto(%d): %v", i, err)
		}
	}
	if err := wr.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	return &buf
}

// numToProto constructs a *rtpb.Complex using a given integer as its field
// values and as counter for repeated field sizes.
func numToProto(i int) *rtpb.Complex {
	msg := &rtpb.Complex{
		Str:  proto.String(fmt.Sprintf("s%d", i)),
		I32:  proto.Int32(int32(i)),
		I64:  proto.Int64(int64(i)),
		Bits: []byte(fmt.Sprintf("b%d", i)),
		SimpleNested: &rtpb.Simple{
			Name: proto.String(fmt.Sprintf("name%d", i)),
		},
	}
	for j := 0; j < i%8; j++ {
		msg.Rep = append(msg.Rep, fmt.Sprintf("rep%d_%d", i, j))
		msg.Group = append(msg.Group, &rtpb.Complex_Group{
			GrpStr: proto.String(fmt.Sprintf("gs%d_%d", i, j)),
		})
	}
	for j, complexNested := 0, msg; j < i%100; j++ {
		nextLevel := &rtpb.Complex{Str: proto.String(fmt.Sprintf("cn%d_%d", i, j))}
		complexNested.ComplexNested, complexNested = nextLevel, nextLevel
	}
	return msg
}

func testReadWriteProtos(t *testing.T, opts *WriterOptions) {
	const N = 1e3
	buf := writeProtos(t, opts, N)
	log.Infof("Compressed size of %q: %d bytes", t.Name(), buf.Len())
	rd := NewReader(bytes.NewReader(buf.Bytes()))
	for i := 0; i < N; i++ {
		expected := numToProto(i)
		var found rtpb.Complex
		if err := rd.NextProto(&found); err != nil {
			t.Fatalf("Read error: %v", err)
		} else if diff := compare.ProtoDiff(&found, expected); diff != "" {
			t.Errorf("Unexpected record:  (-: found; +: expected)\n%s", diff)
		}
	}
}

func TestEmptyRecord(t *testing.T) {
	var buf bytes.Buffer
	wr := NewWriter(&buf, nil)

	if err := wr.Put([]byte{}); err != nil {
		t.Fatalf("Error writing empty record: %v", err)
	} else if err := wr.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}

	rd := NewReader(bytes.NewReader(buf.Bytes()))
	if rec, err := rd.Next(); err != nil {
		t.Fatalf("Error reading empty record: %v", err)
	} else if len(rec) != 0 {
		t.Fatalf("Found non-empty record: %v", rec)
	}

	if rec, err := rd.Next(); err != io.EOF {
		t.Fatalf("Unexpected Next record/error: %v %v", rec, err)
	}
}

func TestWriterSeek(t *testing.T) {
	const N = 1e3

	buf := bytes.NewBuffer(nil)
	wr := NewWriter(buf, nil)

	positions := make([]RecordPosition, N)
	for i := 0; i < N; i++ {
		positions[i] = wr.Position()
		if err := wr.PutProto(numToProto(i)); err != nil {
			t.Fatalf("Error PutProto(%d): %v", i, err)
		}
	}
	if err := wr.Close(); err != nil {
		t.Fatalf("Error Close: %v", err)
	}

	rd := NewReadSeeker(bytes.NewReader(buf.Bytes()))
	for i, p := range positions {
		if err := rd.SeekToRecord(p); err != nil {
			t.Fatalf("Error seeking to record %d at %v: %v", i, p, err)
		}

		expected := numToProto(i)
		var found rtpb.Complex
		if err := rd.NextProto(&found); err != nil {
			t.Fatalf("Read error: %v", err)
		} else if diff := compare.ProtoDiff(&found, expected); diff != "" {
			t.Errorf("Unexpected record:  (-: found; +: expected)\n%s", diff)
		}
	}
}

// TestReaderSeekBoundaryAlignedChunk is a regression test for stale
// block-buffer reuse: a chunk beginning exactly on a 64KiB block boundary was
// undecodable ("bad chunkHeader hash") — or silently decoded as the wrong
// record — by a reader that had sequentially consumed the preceding chunk,
// because readBlock's fast path treated "position exactly at the requested
// block's start" as "that block is already buffered". With no compression the
// file layout grows by one byte per extra record byte, so scanning a window
// of first-record sizes guarantees some iteration places the second chunk
// exactly on the block boundary.
func TestReaderSeekBoundaryAlignedChunk(t *testing.T) {
	second := []byte("second record")
	var aligned bool
	for size := usableBlockSize - 256; size <= usableBlockSize+32; size++ {
		buf := bytes.NewBuffer(nil)
		wr := NewWriter(buf, &WriterOptions{Compression: NoCompression})
		first := make([]byte, size)
		for i := range first {
			first[i] = byte(i)
		}
		if err := wr.Put(first); err != nil {
			t.Fatalf("size %d: error Put: %v", size, err)
		} else if err := wr.Flush(); err != nil {
			t.Fatalf("size %d: error Flush: %v", size, err)
		}
		pos := wr.Position()
		if err := wr.Put(second); err != nil {
			t.Fatalf("size %d: error Put: %v", size, err)
		} else if err := wr.Close(); err != nil {
			t.Fatalf("size %d: error Close: %v", size, err)
		}
		if pos.ChunkBegin%blockSize == 0 {
			aligned = true
		}

		// Read the first record sequentially so the reader's block state
		// mirrors a sequential scan, then seek to the second record.
		rd := NewReadSeeker(bytes.NewReader(buf.Bytes()))
		if rec, err := rd.Next(); err != nil {
			t.Fatalf("size %d: error reading first record: %v", size, err)
		} else if !bytes.Equal(rec, first) {
			t.Fatalf("size %d: unexpected first record", size)
		}
		if err := rd.SeekToRecord(pos); err != nil {
			t.Fatalf("size %d (chunk aligned=%v): error seeking to %v: %v", size, pos.ChunkBegin%blockSize == 0, pos, err)
		}
		if rec, err := rd.Next(); err != nil {
			t.Fatalf("size %d (chunk aligned=%v): error reading second record: %v", size, pos.ChunkBegin%blockSize == 0, err)
		} else if !bytes.Equal(rec, second) {
			t.Fatalf("size %d (chunk aligned=%v): found: %q; expected: %q", size, pos.ChunkBegin%blockSize == 0, rec, second)
		}
	}
	if !aligned {
		t.Fatal("Test window never produced a block-boundary-aligned chunk")
	}
}

func TestReaderSeekRecords(t *testing.T) {
	const N = 1e4
	buf := writeStrings(t, &WriterOptions{}, N)

	rd := NewReadSeeker(bytes.NewReader(buf.Bytes()))
	lastIndex := int64(-1)
	var positions []RecordPosition
	for i := 0; i < N; i++ {
		pos, err := rd.Position()
		if err != nil {
			t.Fatalf("Error getting position: %v", err)
		} else if _, err := rd.Next(); err != nil {
			t.Fatalf("Error reading sequentially: %v", err)
		}
		positions = append(positions, pos)
		idx := pos.index()
		if lastIndex >= idx {
			t.Errorf("Position not monotonically increasing: %d >= %d", lastIndex, idx)
		}
		lastIndex = idx
	}
	if rec, err := rd.Next(); err != io.EOF {
		t.Fatalf("Unexpected Next record/error: %v %v", rec, err)
	}

	// Read all records by seeking to each position in reverse order
	for i := int(N - 1); i >= 0; i-- {
		p := positions[i]
		if err := rd.SeekToRecord(p); err != nil {
			t.Fatalf("Error seeking to record %d at %v: %v", i, p, err)
		}
		rec, err := rd.Next()
		if err != nil {
			t.Fatalf("Read error at %v: %v", p, err)
		} else if string(rec) != fmt.Sprintf("%d", i) {
			t.Errorf("At %v found: %s; expected: %d;", p, hex.EncodeToString(rec), i)
		}
	}
}

func TestReaderSeekKnownPositions(t *testing.T) {
	const N = 1e4
	buf := writeStrings(t, &WriterOptions{}, N)

	rd := NewReadSeeker(bytes.NewReader(buf.Bytes()))
	lastIndex := int64(-1)
	var positions []RecordPosition
	for i := 0; i < N; i++ {
		pos, err := rd.Position()
		if err != nil {
			t.Fatalf("Error getting position: %v", err)
		} else if _, err := rd.Next(); err != nil {
			t.Fatalf("Error reading sequentially: %v", err)
		}
		positions = append(positions, pos)
		idx := pos.index()
		if lastIndex >= idx {
			t.Errorf("Position not monotonically increasing: %d >= %d", lastIndex, idx)
		}
		lastIndex = idx
	}
	if rec, err := rd.Next(); err != io.EOF {
		t.Fatalf("Unexpected Next record/error: %v %v", rec, err)
	}

	// Read all records by seeking to each position in reverse order
	for i := int(N - 1); i >= 0; i-- {
		p := positions[i]
		if err := rd.Seek(p.index()); err != nil {
			t.Fatalf("Error seeking to record %d at %v (%d): %v", i, p, p.index(), err)
		}
		rec, err := rd.Next()
		if err != nil {
			t.Fatalf("Read error at %v: %v", p, err)
		} else if string(rec) != fmt.Sprintf("%d", i) {
			t.Errorf("At %v found: %s; expected: %d;", p, hex.EncodeToString(rec), i)
		}
	}
}

func TestReaderSeekAllPositions(t *testing.T) {
	const N = 1e4
	buf := writeStrings(t, &WriterOptions{}, N).Bytes()
	rd := NewReadSeeker(bytes.NewReader(buf))

	// Ensure every byte position is seekable
	var expected int
	for i := 0; i < len(buf); i++ {
		if err := rd.Seek(int64(i)); err != nil {
			t.Fatalf("Error seeking to %d/%d for %d: %v", i, len(buf), expected, err)
		}
		pos, err := rd.Position()
		if err != nil {
			t.Fatalf("Position error: %v", err)
		}
		rec, err := rd.Next()
		if expected == N-1 {
			if err != io.EOF {
				t.Fatalf("Read past end of file at %d (%v): %v %v", i, pos, rec, err)
			}
		} else if err != nil {
			t.Fatalf("Read error at %d/%d: %v; expected: %d", i, len(buf), err, expected)
		}

		if expected != N-1 && string(rec) != fmt.Sprintf("%d", expected) {
			expected++
			if string(rec) != fmt.Sprintf("%d", expected) {
				t.Fatalf("At %d/%d found: %s; expected: %d;", i, len(buf), string(rec), expected)
			}
		}
	}

	if expected != N-1 {
		t.Fatalf("Failed to read all known records: %d != %d", expected, int(N)-1)
	}
}

func TestRecordsMetadata(t *testing.T) {
	opts := &WriterOptions{
		Transpose:   true,
		Compression: BrotliCompression(4),
	}
	expected := &rmpb.RecordsMetadata{}
	expected.RecordWriterOptions = proto.String(opts.String())

	buf := writeStrings(t, opts, 128)
	rd := NewReader(bytes.NewReader(buf.Bytes()))

	found, err := rd.RecordsMetadata()
	if err != nil {
		log.Fatal(err)
	} else if diff := compare.ProtoDiff(found, expected); diff != "" {
		t.Errorf("Unexpected RecordsMetadata:  (-: found; +: expected)\n%s", diff)
	}
}

func TestReaderNext(t *testing.T) {
	t.Parallel()
	// Valid multi-bucket transposed chunk: bucket 0 holds non-proto payload for
	// 2 records ("second" then "first" in reverse decoding order), bucket 1
	// holds their lengths, with an empty buffer between them to exercise bucket
	// advancement.
	bucket0 := []byte("secondfirst")
	bucket1 := appendUvarints(6, 5)
	multiBucketHdr := transposeHeaderSpec{
		bucketSizes: []uint64{uint64(len(bucket0)), uint64(len(bucket1))},
		bufferSizes: []uint64{uint64(len(bucket0)), 0, uint64(len(bucket1))},
		tags:        []uint64{uint64(nonProtoTag)},
		nexts:       []uint64{0},
		bufferIdxs:  []uint64{0},
	}.encode()
	multiBucketStream := buildRiegeliStream(t, &chunk{
		Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 2},
		Data:   buildUncompressedTransposeData(multiBucketHdr, append(bucket0, bucket1...), []byte{0}),
	})

	largePattern := bytes.Repeat([]byte("abcd"), 32<<10) // 128 KiB (> initialReadCap)
	largeZeros := make([]byte, 128<<10)                  // 128 KiB max-compression zeros

	tests := []struct {
		name   string
		stream []byte
		want   [][]byte
	}{
		{
			name:   "multi_bucket_transposed",
			stream: multiBucketStream,
			want:   [][]byte{[]byte("first"), []byte("second")},
		},
		{
			name:   "empty_record_brotli",
			stream: writeSingleRecordStream(t, &WriterOptions{Compression: BrotliCompression(1)}, []byte{}),
			want:   [][]byte{{}},
		},
		{
			name:   "large_record_uncompressed",
			stream: writeSingleRecordStream(t, &WriterOptions{Compression: NoCompression}, largePattern),
			want:   [][]byte{largePattern},
		},
		{
			name:   "large_record_brotli",
			stream: writeSingleRecordStream(t, &WriterOptions{Compression: BrotliCompression(1)}, largePattern),
			want:   [][]byte{largePattern},
		},
		{
			name:   "large_record_zstd",
			stream: writeSingleRecordStream(t, &WriterOptions{Compression: ZSTDCompression(1)}, largePattern),
			want:   [][]byte{largePattern},
		},
		{
			name:   "large_record_snappy",
			stream: writeSingleRecordStream(t, &WriterOptions{Compression: SnappyCompression}, largePattern),
			want:   [][]byte{largePattern},
		},
		{
			name:   "large_zero_record_snappy",
			stream: writeSingleRecordStream(t, &WriterOptions{Compression: SnappyCompression}, largeZeros),
			want:   [][]byte{largeZeros},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rd := NewReader(bytes.NewReader(tc.stream))
			var got [][]byte
			for {
				rec, err := rd.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("NewReader(%s).Next() unexpected error: %v", tc.name, err)
				}
				got = append(got, rec)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("NewReader(%s).Next() record count = %d, want %d", tc.name, len(got), len(tc.want))
			}
			for i := range tc.want {
				if tc.want[i] != nil && got[i] == nil {
					t.Errorf("NewReader(%s).Next()[%d] = nil, want non-nil empty slice", tc.name, i)
					continue
				}
				if bytes.Equal(got[i], tc.want[i]) {
					continue
				}
				if len(got[i]) <= 64 && len(tc.want[i]) <= 64 {
					t.Errorf("NewReader(%s).Next()[%d] = %q, want %q", tc.name, i, got[i], tc.want[i])
					continue
				}
				diffIdx := 0
				for diffIdx < len(got[i]) && diffIdx < len(tc.want[i]) && got[i][diffIdx] == tc.want[i][diffIdx] {
					diffIdx++
				}
				if diffIdx < len(got[i]) && diffIdx < len(tc.want[i]) {
					t.Errorf("NewReader(%s).Next()[%d] len = %d, want %d; first diff at byte %d: got 0x%02x, want 0x%02x", tc.name, i, len(got[i]), len(tc.want[i]), diffIdx, got[i][diffIdx], tc.want[i][diffIdx])
				} else {
					t.Errorf("NewReader(%s).Next()[%d] len = %d, want %d (prefix matches through byte %d)", tc.name, i, len(got[i]), len(tc.want[i]), diffIdx)
				}
			}
		})
	}
}

func TestReaderNextError(t *testing.T) {
	t.Parallel()
	var emptyHash [8]byte
	binary.LittleEndian.PutUint64(emptyHash[:], hashBytes(nil))

	simpleChunkBody := []byte{byte(noCompression), 1, 1, 'a'}
	var simpleChunkHash [8]byte
	binary.LittleEndian.PutUint64(simpleChunkHash[:], hashBytes(simpleChunkBody))

	nonProtoData := []byte{'x'}
	nonProtoLen := appendUvarints(1 << 34)
	nonProtoBucket := append(append([]byte{}, nonProtoData...), nonProtoLen...)
	delimitedBucket := appendUvarints(1 << 34)
	delimitedTag := uint64((1 << 3) | protoBytesType)
	varintTag := uint64((1 << 3) | protoVarintType)

	tests := []struct {
		name    string
		stream  []byte
		wantErr string
	}{
		{
			name: "chunk_oversized_data_size_eof",
			stream: buildRawChunkStream(t, chunkHeader{
				ChunkType:  recordChunkType,
				DataSize:   1 << 34,
				NumRecords: 1,
			}, nil),
			wantErr: "reading chunk data: EOF",
		},
		{
			name: "chunk_oversized_data_size_truncated",
			stream: buildRawChunkStream(t, chunkHeader{
				ChunkType:  recordChunkType,
				DataSize:   1 << 34,
				NumRecords: 1,
			}, make([]byte, 16)),
			wantErr: "reading chunk data: unexpected EOF",
		},
		{
			name: "chunk_data_size_sign_overflow",
			stream: buildRawChunkStream(t, chunkHeader{
				ChunkType:  recordChunkType,
				DataSize:   1 << 63,
				NumRecords: 1,
				DataHash:   emptyHash,
			}, nil),
			wantErr: "exceeds maximum int",
		},
		{
			name: "chunk_oversized_num_records_missing_padding",
			stream: buildRawChunkStream(t, chunkHeader{
				ChunkType:       recordChunkType,
				DataSize:        uint64(len(simpleChunkBody)),
				DataHash:        simpleChunkHash,
				NumRecords:      1 << 40,
				DecodedDataSize: 1,
			}, simpleChunkBody),
			wantErr: "failed to discard padding",
		},
		{
			name: "brotli_oversized_declared_size",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: recordChunkType, NumRecords: 1},
				Data:   buildRecordChunkData(brotliCompression, append(appendUvarints(1<<34), 0x00), nil),
			}),
			wantErr: "error decompressing record sizes",
		},
		{
			name: "brotli_declared_size_sign_overflow",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: recordChunkType, NumRecords: 1},
				Data:   buildRecordChunkData(brotliCompression, append(appendUvarints(1<<63), 0x00), nil),
			}),
			wantErr: "exceeds maximum int",
		},
		{
			name: "zstd_oversized_declared_size",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: recordChunkType, NumRecords: 1},
				Data:   buildRecordChunkData(zstdCompression, append(appendUvarints(1<<34), 0x00), nil),
			}),
			wantErr: "error decompressing record sizes",
		},
		{
			name: "snappy_internal_length_mismatch",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: recordChunkType, NumRecords: 1},
				Data:   buildRecordChunkData(snappyCompression, appendUvarints(1, 1<<30), nil),
			}),
			wantErr: "does not match declared size",
		},
		{
			name: "snappy_corrupt_internal_length",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: recordChunkType, NumRecords: 1},
				Data:   buildRecordChunkData(snappyCompression, appendUvarints(1, 1<<34), nil),
			}),
			wantErr: "reading snappy decoded length",
		},
		{
			name: "snappy_oversized_matching_length",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: recordChunkType, NumRecords: 1},
				Data:   buildRecordChunkData(snappyCompression, appendUvarints(1<<30, 1<<30), nil),
			}),
			wantErr: "exceeds maximum possible expansion",
		},
		{
			name: "record_num_records_exceeds_sizes_buf",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: recordChunkType, NumRecords: 10, DecodedDataSize: 1},
				Data:   simpleChunkBody,
			}),
			wantErr: "exceeds record sizes buffer length",
		},
		{
			name: "record_compressed_sizes_sign_overflow",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: recordChunkType, NumRecords: 1},
				Data:   append([]byte{byte(noCompression)}, appendUvarints(1<<63)...),
			}),
			wantErr: "not enough data for CompressedSizes",
		},
		{
			name: "file_metadata_oversized_header_size",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: fileMetadataChunkType},
				Data:   append([]byte{byte(noCompression)}, appendUvarints(1<<34)...),
			}),
			wantErr: "reading header: size",
		},
		{
			name: "transposed_oversized_header_size",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   append([]byte{byte(noCompression)}, appendUvarints(1<<34)...),
			}),
			wantErr: "reading header: size",
		},
		{
			name: "transposed_truncated_header_size",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   append([]byte{byte(noCompression)}, appendUvarints(10)...),
			}),
			wantErr: "reading header: size 10 exceeds remaining bytes 0",
		},
		{
			name: "transposed_oversized_num_buckets",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1<<30, 1), nil, nil),
			}),
			wantErr: "invalid num_buckets",
		},
		{
			name: "transposed_oversized_num_buffers",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1<<30, 0), nil, nil),
			}),
			wantErr: "invalid num_buffers",
		},
		{
			name: "transposed_num_buffers_exceeds_header",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				// 3 remaining header bytes: numBuckets (2) and numBuffers (2) each fit
				// individually, but together exceed hdr.Len().
				Data: buildUncompressedTransposeData(appendUvarints(2, 2, 0, 0, 0), nil, nil),
			}),
			wantErr: "invalid num_buffers",
		},
		{
			name: "transposed_oversized_bucket_size",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1, 1<<34), nil, nil),
			}),
			wantErr: "reading bucket[0]: size",
		},
		{
			name: "transposed_oversized_buffer_size",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1, 1, 1<<34), []byte{0x01}, nil),
			}),
			wantErr: "reading buffer[0] from bucket[0]: size",
		},
		{
			name: "transposed_oversized_num_states",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1, 1, 1, 1<<30), []byte{0x01}, nil),
			}),
			wantErr: "invalid num_states",
		},
		{
			name: "transposed_zero_num_states",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data:   buildUncompressedTransposeData(appendUvarints(1, 1, 1, 1, 0), []byte{0x01}, nil),
			}),
			wantErr: "invalid num_states",
		},
		{
			name: "transposed_next_state_signed_overflow",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{1},
						bufferSizes: []uint64{1},
						tags:        []uint64{uint64(noOpTag)},
						nexts:       []uint64{(1 << 63) + 1},
					}.encode(),
					[]byte{0x01}, nil,
				),
			}),
			wantErr: "invalid state transition",
		},
		{
			name: "transposed_implicit_loop",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{0},
						bufferSizes: []uint64{0},
						tags:        []uint64{varintTag},
						nexts:       []uint64{1}, // implicit self-loop (1 - numStates == 0)
						subtypes:    []byte{byte(varintInline0Subtype)},
					}.encode(),
					nil, nil,
				),
			}),
			wantErr: "implicit loop",
		},
		{
			name: "transposed_truncated_subtypes",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					appendUvarints(1, 1, 0, 0, 1, varintTag, 0),
					nil, nil,
				),
			}),
			wantErr: "reading subtypes: size",
		},
		{
			name: "transposed_non_proto_buffer_index_out_of_bounds",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{1},
						bufferSizes: []uint64{1},
						tags:        []uint64{uint64(nonProtoTag)},
						nexts:       []uint64{0},
						bufferIdxs:  []uint64{5},
					}.encode(),
					[]byte{0x01}, nil,
				),
			}),
			wantErr: "invalid state[0].buffer_index",
		},
		{
			name: "transposed_proto_buffer_index_out_of_bounds",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{1},
						bufferSizes: []uint64{1},
						tags:        []uint64{delimitedTag},
						nexts:       []uint64{0},
						bufferIdxs:  []uint64{5},
					}.encode(),
					[]byte{0x01}, nil,
				),
			}),
			wantErr: "invalid state[0].buffer_index",
		},
		{
			name: "transposed_initial_state_out_of_bounds",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{1},
						bufferSizes: []uint64{1},
						tags:        []uint64{uint64(noOpTag)},
						nexts:       []uint64{0},
						initState:   5,
					}.encode(),
					[]byte{0x01}, nil,
				),
			}),
			wantErr: "invalid initial_state",
		},
		{
			name: "transposed_transition_offset_out_of_bounds",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{0},
						bufferSizes: []uint64{0},
						tags:        []uint64{uint64(noOpTag)},
						nexts:       []uint64{0},
					}.encode(),
					nil, []byte{1 << 2},
				),
			}),
			wantErr: "invalid transition offset",
		},
		{
			name: "transposed_mismatching_num_records",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 5},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{0},
						bufferSizes: []uint64{0},
						tags:        []uint64{uint64(startOfMessageTag)},
						nexts:       []uint64{0},
					}.encode(),
					nil, nil,
				),
			}),
			wantErr: "mismatching number of transposed records",
		},
		{
			name: "transposed_too_many_emitted_records",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{0},
						bufferSizes: []uint64{0},
						tags:        []uint64{uint64(startOfMessageTag)},
						nexts:       []uint64{0},
					}.encode(),
					nil, []byte{0},
				),
			}),
			wantErr: "too many records",
		},
		{
			name: "transposed_oversized_non_proto_length",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{uint64(len(nonProtoBucket))},
						bufferSizes: []uint64{uint64(len(nonProtoData)), uint64(len(nonProtoLen))},
						tags:        []uint64{uint64(nonProtoTag)},
						nexts:       []uint64{0},
						bufferIdxs:  []uint64{0},
					}.encode(),
					nonProtoBucket, nil,
				),
			}),
			wantErr: "reading non-proto: size",
		},
		{
			name: "transposed_oversized_delimited_string_size",
			stream: buildRiegeliStream(t, &chunk{
				Header: chunkHeader{ChunkType: transposedChunkType, NumRecords: 1},
				Data: buildUncompressedTransposeData(
					transposeHeaderSpec{
						bucketSizes: []uint64{uint64(len(delimitedBucket))},
						bufferSizes: []uint64{uint64(len(delimitedBucket))},
						tags:        []uint64{delimitedTag, uint64(startOfMessageTag)},
						nexts:       []uint64{3, 1}, // state 0 -> implicit state 1 (1+2=3); state 1 -> state 1
						bufferIdxs:  []uint64{0},
					}.encode(),
					delimitedBucket, nil,
				),
			}),
			wantErr: "reading delimited string data: size",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rd := NewReader(bytes.NewReader(tc.stream))
			got, err := rd.Next()
			if err == nil {
				t.Fatalf("NewReader(%s).Next() = (%v, nil), want error containing %q", tc.name, got, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("NewReader(%s).Next() error = %q, want substring %q", tc.name, err.Error(), tc.wantErr)
			}
		})
	}
}

type transposeHeaderSpec struct {
	bucketSizes []uint64
	bufferSizes []uint64
	tags        []uint64
	nexts       []uint64
	subtypes    []byte
	bufferIdxs  []uint64
	initState   uint64
}

func (s transposeHeaderSpec) encode() []byte {
	var out []byte
	out = append(out, appendUvarints(uint64(len(s.bucketSizes)), uint64(len(s.bufferSizes)))...)
	out = append(out, appendUvarints(s.bucketSizes...)...)
	out = append(out, appendUvarints(s.bufferSizes...)...)
	out = append(out, appendUvarints(uint64(len(s.tags)))...)
	out = append(out, appendUvarints(s.tags...)...)
	out = append(out, appendUvarints(s.nexts...)...)
	out = append(out, s.subtypes...)
	out = append(out, appendUvarints(s.bufferIdxs...)...)
	out = append(out, appendUvarints(s.initState)...)
	return out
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

func buildRecordChunkData(ct compressionType, sizes, vals []byte) []byte {
	var buf bytes.Buffer
	buf.WriteByte(byte(ct))
	buf.Write(appendUvarints(uint64(len(sizes))))
	buf.Write(sizes)
	buf.Write(vals)
	return buf.Bytes()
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
		if c.Header.DataSize == 0 {
			c.Header.DataSize = uint64(len(c.Data))
		}
		if _, err := c.WriteTo(bw, bw.pos); err != nil {
			t.Fatalf("writing chunk[%d]: %v", i, err)
		}
	}
	return buf.Bytes()
}

func buildRawChunkStream(t *testing.T, h chunkHeader, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	bw := &blockWriter{w: &buf}
	if _, err := fileSignatureChunk().WriteTo(bw, bw.pos); err != nil {
		t.Fatalf("writing file signature: %v", err)
	}
	var raw [chunkHeaderSize]byte
	h.Marshal(raw[:])
	if _, err := bw.WriteChunk(append(raw[:], body...)); err != nil {
		t.Fatalf("writing crafted chunk: %v", err)
	}
	return buf.Bytes()
}

func writeSingleRecordStream(t *testing.T, opts *WriterOptions, rec []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	wr := NewWriter(&buf, opts)
	if err := wr.Put(rec); err != nil {
		t.Fatalf("NewWriter(%s).Put() failed: %v", opts, err)
	}
	if err := wr.Close(); err != nil {
		t.Fatalf("NewWriter(%s).Close() failed: %v", opts, err)
	}
	return buf.Bytes()
}

// TODO(schroederc): test transposed chunks
// TODO(schroederc): test padding
