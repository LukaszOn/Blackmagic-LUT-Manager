package lut

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"lutmanager/internal/testfixture"
)

func TestIdentity33ParseAndAxes(t *testing.T) {
	cube, err := Parse(context.Background(), strings.NewReader(testfixture.Identity33()))
	if err != nil {
		t.Fatal(err)
	}
	if cube.Title != "Identity 33" || cube.Size != 33 || len(cube.Points) != 35937 {
		t.Fatal("unexpected parsed metadata")
	}
	for index, want := range map[int]RGB{0: {0, 0, 0}, 1: {1.0 / 32, 0, 0}, 32: {1, 0, 0}, 33: {0, 1.0 / 32, 0}, 1089: {0, 0, 1.0 / 32}, 35936: {1, 1, 1}} {
		if cube.Points[index] != want {
			t.Fatalf("point %d: got %v want %v", index, cube.Points[index], want)
		}
	}
}

func TestCUBETextConventions(t *testing.T) {
	data := strings.Replace(testfixture.Identity33(), `TITLE "Identity 33"`, "TITLE \"Zażółć # LUT\" # trailing comment", 1)
	data = "\ufeff\n" + strings.ReplaceAll(data, "\n", "\r\n")
	data = strings.Replace(data, "0.00000000 0.00000000 0.00000000", "-0\t+0.0\t0e0 # RGB comment", 1)
	cube, err := Parse(context.Background(), strings.NewReader(data))
	if err != nil || cube.Title != "Zażółć # LUT" {
		t.Fatalf("%+v %v", cube, err)
	}
	withoutTitle := strings.Replace(testfixture.Identity33(), "TITLE \"Identity 33\"\n", "", 1)
	if cube, err := Parse(context.Background(), strings.NewReader(withoutTitle)); err != nil || cube.Title != "" {
		t.Fatalf("%+v %v", cube, err)
	}
}

func TestCUBERejectsUnsupportedAndMalformedFiles(t *testing.T) {
	valid := testfixture.Identity33()
	first := "0.00000000 0.00000000 0.00000000"
	cases := []struct{ name, data, message string }{
		{"empty", "", "missing"},
		{"missing_size", strings.Replace(valid, "LUT_3D_SIZE 33\n", "", 1), "missing size"},
		{"small_size", strings.Replace(valid, "LUT_3D_SIZE 33", "LUT_3D_SIZE 17", 1), "only LUT_3D_SIZE 33"},
		{"huge_size", "LUT_3D_SIZE 9999999999999999999999", "only LUT_3D_SIZE 33"},
		{"one_dimensional", "LUT_1D_SIZE 33\n", "1D"},
		{"combined", "LUT_1D_SIZE 33\n" + valid, "1D"},
		{"duplicate_size", "LUT_3D_SIZE 33\n" + valid, "duplicate"},
		{"duplicate_title", "TITLE \"Other\"\n" + valid, "duplicate TITLE"},
		{"bad_title", strings.Replace(valid, `TITLE "Identity 33"`, `TITLE unquoted`, 1), "quoted"},
		{"extra_title_text", strings.Replace(valid, `TITLE "Identity 33"`, `TITLE "A" extra "B"`, 1), "quoted"},
		{"missing_row", strings.Replace(valid, first+"\n", "", 1), "got 35936"},
		{"extra_row", valid + "0 0 0\n", "excess data"},
		{"late_header", valid + "TITLE \"Late\"\n", "headers must precede"},
		{"nan", strings.Replace(valid, first, "NaN 0 0", 1), "finite decimal"},
		{"infinite", strings.Replace(valid, first, "0 +Inf 0", 1), "finite decimal"},
		{"overflow", strings.Replace(valid, first, "0 0 1e999", 1), "finite decimal"},
		{"negative", strings.Replace(valid, first, "-0.001 0 0", 1), "outside supported range"},
		{"above_one", strings.Replace(valid, first, "0 1.00001 0", 1), "outside supported range"},
		{"too_few_channels", strings.Replace(valid, first, "0 0", 1), "three decimal"},
		{"too_many_channels", strings.Replace(valid, first, "0 0 0 0", 1), "three decimal"},
		{"hexadecimal", strings.Replace(valid, first, "0x1p-1 0 0", 1), "finite decimal"},
		{"decimal_comma", strings.Replace(valid, first, "0,5 0 0", 1), "finite decimal"},
		{"domain_min", strings.Replace(valid, "DOMAIN_MIN 0 0 0", "DOMAIN_MIN 0.1 0 0", 1), "non-default DOMAIN_MIN"},
		{"domain_max", strings.Replace(valid, "DOMAIN_MAX 1 1 1", "DOMAIN_MAX 0.5 1 1", 1), "non-default DOMAIN_MAX"},
		{"duplicate_domain", "DOMAIN_MIN 0 0 0\n" + valid, "duplicate DOMAIN_MIN"},
		{"unknown_header", "LUT_3D_INPUT_RANGE 0 1\n" + valid, "unsupported header"},
		{"invalid_utf8", "# \xff\n" + valid, "UTF-8"},
		{"nul", "# \x00\n" + valid, "NUL"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cube, err := Parse(context.Background(), strings.NewReader(c.data))
			var parseError *ParseError
			if cube != nil || !errors.As(err, &parseError) || !strings.Contains(err.Error(), c.message) {
				t.Fatalf("cube=%v err=%v; want %q", cube, err, c.message)
			}
		})
	}
}

type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestCUBEBoundsIOAndCancellation(t *testing.T) {
	if _, err := Parse(context.Background(), failReader{}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if _, err := Parse(context.Background(), strings.NewReader("#"+strings.Repeat("x", MaxLineBytes))); err == nil {
		t.Fatal("accepted oversized line")
	}
	large := strings.Repeat("#"+strings.Repeat("x", 1022)+"\n", MaxFileBytes/1024+1)
	if _, err := Parse(context.Background(), strings.NewReader(large)); err == nil {
		t.Fatal("accepted oversized file")
	}
	if _, err := LoadBytes(context.Background(), strings.NewReader(large)); err == nil {
		t.Fatal("loaded oversized file")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Parse(ctx, strings.NewReader("")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := LoadBytes(ctx, strings.NewReader("")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func FuzzParse(f *testing.F) {
	for _, seed := range []string{"", "LUT_3D_SIZE 33\n0 0 0\n", "TITLE \"#\"\nLUT_1D_SIZE 33", "\xff\x00"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		cube, err := Parse(context.Background(), strings.NewReader(text))
		if err == nil && (cube == nil || cube.Size != Size || len(cube.Points) != PointCount) {
			t.Fatal("successful parse with invalid dimensions")
		}
	})
}
