// Package artifact is the container of the languages' embedded artifacts (TypeScript's npm stubs and Standard
// types, Rust's standard-library shapes and crate stubs): gzip of one JSON header line followed by blobs, each
// checked against the SHA-256 its header records. The blobs are the language's own records; the container never
// reads them.
package artifact

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
)

// Blob locates one blob: its SHA-256 and length.
type Blob struct {
	SHA string `json:"sha"`
	Len int    `json:"len"`
}

// BlobOf describes b.
func BlobOf(b []byte) Blob {
	sum := sha256.Sum256(b)
	return Blob{SHA: hex.EncodeToString(sum[:]), Len: len(b)}
}

// SHA is the hex SHA-256 of b.
func SHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Digest hashes an artifact's identity lines (its inputs as its header lists them, in order) and its blobs.
func Digest(lines []string, blobs [][]byte) string {
	h := sha256.New()
	for _, l := range lines {
		h.Write([]byte(l + "\n"))
	}
	for _, b := range blobs {
		h.Write([]byte(strconv.Itoa(len(b)) + "\n"))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Encode writes header (JSON) and blobs, gzip-compressed at the best level so the artifact is byte-stable.
func Encode(w io.Writer, header any, blobs [][]byte) error {
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return fmt.Errorf("opening gzip: %w", err)
	}
	head, err := json.Marshal(header)
	if err != nil {
		return fmt.Errorf("encoding the artifact header: %w", err)
	}
	if _, err := zw.Write(append(head, '\n')); err != nil {
		return fmt.Errorf("writing the artifact header: %w", err)
	}
	for _, b := range blobs {
		if _, err := zw.Write(b); err != nil {
			return fmt.Errorf("writing a blob: %w", err)
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("closing gzip: %w", err)
	}
	return nil
}

// Decode reads an artifact: the header into header, then the blobs blobsOf(header) lists, each checked against its
// hash; trailing bytes are corruption.
func Decode(r io.Reader, header any, blobsOf func() []Blob) ([][]byte, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("opening the artifact: %w", err)
	}
	br := bufio.NewReader(zr)
	head, err := br.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("reading the artifact header: %w", err)
	}
	if err := json.Unmarshal(head, header); err != nil {
		return nil, fmt.Errorf("decoding the artifact header: %w", err)
	}
	var out [][]byte
	for i, b := range blobsOf() {
		if b.Len < 0 {
			return nil, fmt.Errorf("blob %d has a negative length", i)
		}
		buf := make([]byte, b.Len)
		if _, err := io.ReadFull(br, buf); err != nil {
			return nil, fmt.Errorf("reading blob %d: %w", i, err)
		}
		if SHA(buf) != b.SHA {
			return nil, fmt.Errorf("blob %d does not match its hash", i)
		}
		out = append(out, buf)
	}
	if _, err := br.ReadByte(); !errors.Is(err, io.EOF) {
		return nil, errors.Join(errors.New("the artifact has trailing bytes"), err)
	}
	return out, nil
}

// Layout identifies the layout of record types: their field names and types, recursively, hashed. An artifact
// records the layout of the language records its blobs hold, and its staleness test compares it.
func Layout(types ...reflect.Type) string {
	var b strings.Builder
	for _, t := range types {
		describe(&b, t)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func describe(b *strings.Builder, t reflect.Type) {
	switch t.Kind() {
	case reflect.Struct:
		b.WriteString("{")
		for i := 0; i < t.NumField(); i++ {
			b.WriteString(t.Field(i).Name + ":")
			describe(b, t.Field(i).Type)
			b.WriteString(";")
		}
		b.WriteString("}")
	case reflect.Slice:
		b.WriteString("[]")
		describe(b, t.Elem())
	case reflect.Array:
		fmt.Fprintf(b, "[%d]", t.Len())
		describe(b, t.Elem())
	default:
		b.WriteString(t.Kind().String())
	}
}
