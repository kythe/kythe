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
	"fmt"
	"io"
	"io/ioutil"

	"github.com/DataDog/zstd"
	"github.com/golang/snappy"
	"github.com/google/brotli/go/cbrotli"
)

const (
	// maxRiegeliAllocBytes bounds per-chunk memory allocated while reading or
	// decompressing a single Riegeli chunk.
	maxRiegeliAllocBytes = 64 << 20

	// maxTransposeCount bounds the number of buckets, buffers, or states in a
	// transposed chunk header.
	maxTransposeCount = 1 << 20

	// maxChunkRecords bounds the number of records in a single chunk so that
	// decoded [][]byte slice headers stay within maxRiegeliAllocBytes (24 bytes
	// per slice header on 64-bit platforms).
	maxChunkRecords = maxRiegeliAllocBytes / 24

	// initialReadCap bounds the initial buffer capacity when reading chunks or
	// compressed streams incrementally before EOF is observed.
	initialReadCap = 64 << 10
)

// readExact incrementally reads exactly size bytes from r while bounding size
// to maxRiegeliAllocBytes and capping the initial buffer capacity at
// initialReadCap.
func readExact(r io.Reader, size uint64) ([]byte, error) {
	if size == 0 {
		return nil, nil
	}
	if size > maxRiegeliAllocBytes {
		return nil, fmt.Errorf("read size %d exceeds limit %d", size, maxRiegeliAllocBytes)
	}
	initCap := size
	if initCap > initialReadCap {
		initCap = initialReadCap
	}
	buf := bytes.NewBuffer(make([]byte, 0, int(initCap)))
	n, err := io.CopyN(buf, r, int64(size))
	if err != nil {
		if err == io.EOF {
			if n == 0 {
				return nil, io.EOF
			}
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return buf.Bytes(), nil
}

func decompress(r byteReader, c compressionType, maxSize uint64) ([]byte, error) {
	size, err := binary.ReadUvarint(r)
	if err != nil {
		return nil, fmt.Errorf("bad varint prefix for compressed block: %v", err)
	}
	if size > maxSize {
		return nil, fmt.Errorf("compressed block decoded size %d exceeds limit %d", size, maxSize)
	}

	var rd io.ReadCloser
	switch c {
	case brotliCompression:
		rd = cbrotli.NewReader(r)
	case zstdCompression:
		rd = zstd.NewReader(r)
	case snappyCompression:
		// TODO(schroederc): eliminate copy
		all, err := ioutil.ReadAll(r)
		if err != nil {
			return nil, err
		}
		dLen, err := snappy.DecodedLen(all)
		if err != nil {
			return nil, fmt.Errorf("reading snappy decoded length: %v", err)
		}
		if dLen < 0 || uint64(dLen) != size {
			return nil, fmt.Errorf("snappy decoded length %d does not match declared size %d", dLen, size)
		}
		return snappy.Decode(make([]byte, size), all)
	default:
		return nil, fmt.Errorf("unsupported compression_type: '%s'", []byte{byte(c)})
	}

	decoded, err := readExact(rd, size)
	if err != nil {
		rd.Close()
		return nil, err
	}
	return decoded, rd.Close()
}

// A compressor builds a Riegeli compressed block.
type compressor interface {
	writerTo
	io.Closer
}

func newCompressor(opts *WriterOptions) (compressor, error) {
	buf := bytes.NewBuffer(nil)
	switch opts.compressionType() {
	case noCompression:
		return &nopCompressorClose{buf}, nil
	case brotliCompression:
		brotliOpts := cbrotli.WriterOptions{Quality: opts.compressionLevel()}
		w := cbrotli.NewWriter(buf, brotliOpts)
		return &sizePrefixedWriterTo{buf: buf, WriteCloser: w}, nil
	case zstdCompression:
		lvl := opts.compressionLevel()
		return &sizePrefixedWriterTo{buf: buf, WriteCloser: &batchCompressor{
			Compress: func(src []byte) ([]byte, error) { return zstd.CompressLevel(nil, src, lvl) },
			Buffer:   buf,
		}}, nil
	case snappyCompression:
		return &sizePrefixedWriterTo{buf: buf, WriteCloser: &batchCompressor{
			Compress: func(src []byte) ([]byte, error) { return snappy.Encode(nil, src), nil },
			Buffer:   buf,
		}}, nil
	default:
		return nil, fmt.Errorf("unsupported compression_type: '%s'", []byte{byte(opts.compressionType())})
	}
}

// A batchCompressor buffers all bytes written to it.  On Close, the Buffer is compressed.
type batchCompressor struct {
	Compress func([]byte) ([]byte, error)
	Buffer   *bytes.Buffer
}

// Write implements part of the io.WriteCloser interface.
func (b *batchCompressor) Write(buf []byte) (int, error) { return b.Buffer.Write(buf) }

// Close implements part of the io.WriteCloser interface.
func (b *batchCompressor) Close() error {
	compressed, err := b.Compress(b.Buffer.Bytes())
	if err != nil {
		return err
	}
	*b.Buffer = *bytes.NewBuffer(compressed)
	return nil
}

type sizePrefixedWriterTo struct {
	buf *bytes.Buffer
	io.WriteCloser
	prefix       []byte
	uncompressed uint64
}

// Write implements part of the compressor interface.
func (w *sizePrefixedWriterTo) Write(b []byte) (int, error) {
	n, err := w.WriteCloser.Write(b)
	w.uncompressed += uint64(n)
	return n, err
}

// Close implements part of the compressor interface.
func (w *sizePrefixedWriterTo) Close() error {
	if err := w.WriteCloser.Close(); err != nil {
		return err
	}

	w.prefix = make([]byte, binary.MaxVarintLen64)
	n := int64(binary.PutUvarint(w.prefix[:], w.uncompressed))
	w.prefix = w.prefix[:n]

	return nil
}

// WriteTo implements part of the compressor interface.
func (w *sizePrefixedWriterTo) WriteTo(out io.Writer) (int64, error) {
	if n, err := out.Write(w.prefix); err != nil {
		return int64(n), err
	}
	n, err := w.buf.WriteTo(out)
	n += int64(len(w.prefix))
	return n, err
}

// Len implements part of the compressor interface.
func (w *sizePrefixedWriterTo) Len() int { return len(w.prefix) + w.buf.Len() }

type byteReader interface {
	io.Reader
	io.ByteReader
}

type writerTo interface {
	io.WriterTo
	io.Writer

	// Len returns the total data that will be written by WriteTo.
	Len() int
}

// A nopCompressorClose trivially implements io.Closer for a writerTo.
type nopCompressorClose struct{ writerTo }

// Close implements the io.Closer interface.
func (nopCompressorClose) Close() error { return nil }
