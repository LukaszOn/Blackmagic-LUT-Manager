// Package lut implements the strict 33-point CUBE subset accepted by LUT Manager.
// It has no USB dependencies and does not imply hardware compatibility.
package lut

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const Size = 33
const PointCount = Size * Size * Size
const MaxFileBytes = 16 << 20
const MaxLineBytes = 64 << 10

type RGB [3]float64

// Cube retains file order. No resampling, clamping or domain conversion occurs.
type Cube struct {
	Title  string `json:"title"`
	Size   int    `json:"size"`
	Points []RGB  `json:"-"`
}

type ParseError struct {
	Line   int
	Reason string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("CUBE line %d: %s", e.Line, e.Reason)
}

// LoadBytes limits input before allocating and checks cancellation between reads.
// Importers hash and store these exact bytes, not a reserialized Cube.
func LoadBytes(ctx context.Context, reader io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(contextReader{ctx, reader}, MaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileBytes {
		return nil, fmt.Errorf("CUBE exceeds %d-byte limit", MaxFileBytes)
	}
	return data, ctx.Err()
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func Parse(ctx context.Context, reader io.Reader) (*Cube, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limited := &io.LimitedReader{R: contextReader{ctx, reader}, N: MaxFileBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 4096), MaxLineBytes)
	cube := &Cube{Size: Size, Points: make([]RGB, 0, PointCount)}
	seen := make(map[string]bool)
	lineNumber := 0
	fail := func(message string) (*Cube, error) { return nil, &ParseError{lineNumber, message} }
	for scanner.Scan() {
		lineNumber++
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if limited.N == 0 {
			return fail("file exceeds 16 MiB limit")
		}
		line := scanner.Text()
		if lineNumber == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		if !utf8.ValidString(line) || strings.ContainsRune(line, '\x00') {
			return fail("expected UTF-8 text without NUL bytes")
		}
		line = strings.TrimSpace(withoutComment(line))
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		key := fields[0]
		switch key {
		case "TITLE", "LUT_3D_SIZE", "DOMAIN_MIN", "DOMAIN_MAX", "LUT_1D_SIZE":
			if len(cube.Points) != 0 {
				return fail("headers must precede RGB data")
			}
			if seen[key] {
				return fail("duplicate " + key)
			}
			seen[key] = true
			switch key {
			case "TITLE":
				value := strings.TrimSpace(strings.TrimPrefix(line, key))
				if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' || strings.Contains(value[1:len(value)-1], "\"") {
					return fail("TITLE must be one quoted string; embedded quotes are unsupported")
				}
				cube.Title = value[1 : len(value)-1]
			case "LUT_1D_SIZE":
				return fail("1D and combined 1D+3D LUTs are unsupported; use a pure 33x33x33 3D LUT")
			case "LUT_3D_SIZE":
				if len(fields) != 2 {
					return fail("LUT_3D_SIZE requires one integer")
				}
				n, err := strconv.Atoi(fields[1])
				if err != nil || n != Size {
					return fail("only LUT_3D_SIZE 33 is supported; no automatic resampling")
				}
			case "DOMAIN_MIN", "DOMAIN_MAX":
				value, err := parseRGB(fields[1:])
				if err != nil {
					return fail(key + ": " + err.Error())
				}
				want := RGB{0, 0, 0}
				if key == "DOMAIN_MAX" {
					want = RGB{1, 1, 1}
				}
				if value != want {
					return fail("non-default " + key + " is unsupported; domain conversion is not implemented")
				}
			}
		default:
			if !seen["LUT_3D_SIZE"] {
				return fail("expected LUT_3D_SIZE 33 before data; unsupported header or missing size")
			}
			if len(cube.Points) == PointCount {
				return fail(fmt.Sprintf("excess data: expected exactly %d RGB rows", PointCount))
			}
			point, err := parseRGB(fields)
			if err != nil {
				return fail("invalid RGB row or unsupported header: " + err.Error())
			}
			cube.Points = append(cube.Points, point)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("CUBE near line %d (maximum line %d bytes): %w", lineNumber+1, MaxLineBytes-1, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limited.N == 0 {
		return fail("file exceeds 16 MiB limit")
	}
	if !seen["LUT_3D_SIZE"] {
		return fail("missing LUT_3D_SIZE 33")
	}
	if len(cube.Points) != PointCount {
		return fail(fmt.Sprintf("expected %d RGB rows, got %d", PointCount, len(cube.Points)))
	}
	return cube, nil
}

// '#' inside TITLE is literal, including when followed by a trailing comment.
func withoutComment(line string) string {
	quoted := false
	for index, char := range line {
		if char == '"' {
			quoted = !quoted
		}
		if char == '#' && !quoted {
			return line[:index]
		}
	}
	return line
}

var decimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func parseRGB(fields []string) (RGB, error) {
	var point RGB
	if len(fields) != 3 {
		return point, errors.New("expected exactly three decimal RGB values")
	}
	for channel, text := range fields {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || !decimal.MatchString(text) {
			return point, fmt.Errorf("channel %d: expected a finite decimal number, got %q", channel+1, text)
		}
		if value < 0 || value > 1 {
			return point, fmt.Errorf("channel %d: value %s outside supported range [0,1]; no clamping", channel+1, text)
		}
		point[channel] = value
	}
	return point, nil
}
