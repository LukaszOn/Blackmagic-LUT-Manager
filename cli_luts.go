package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"lutmanager/internal/library"
	"lutmanager/internal/lut"
)

type validationResult struct {
	Status           string `json:"status"`
	Title            string `json:"title"`
	Size             int    `json:"size"`
	PointCount       int    `json:"point_count"`
	SourceSHA256     string `json:"source_sha256"`
	CandidateBytes   int    `json:"candidate_bytes"`
	CandidateSHA256  string `json:"candidate_sha256"`
	HardwareVerified bool   `json:"hardware_verified"`
}

func runLUTs(ctx context.Context, args []string, out, errOut io.Writer) int {
	if len(args) == 0 || (args[0] != "validate" && args[0] != "import" && args[0] != "list") {
		fmt.Fprintln(errOut, "expected: luts validate | import | list (no USB operations)")
		return 2
	}
	command := args[0]
	flags := flag.NewFlagSet("luts "+command, flag.ContinueOnError)
	flags.SetOutput(errOut)
	var source, alias, root string
	if command != "list" {
		flags.StringVar(&source, "file", "", "source .cube file")
	}
	if command == "import" {
		flags.StringVar(&alias, "alias", "", "display label; defaults to TITLE or filename")
	}
	if command != "validate" {
		flags.StringVar(&root, "library-dir", "", "override local library directory")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 || (command != "list" && source == "") {
		fmt.Fprintln(errOut, "unexpected arguments or missing --file")
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(errOut, err)
		if ctx.Err() != nil {
			return 3
		}
		return 1
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	var output any
	if command == "validate" {
		result, err := validateFile(ctx, source)
		if err != nil {
			return fail(err)
		}
		output = result
	} else {
		if root == "" {
			var err error
			root, err = library.DefaultRoot()
			if err != nil {
				return fail(err)
			}
		}
		catalogue, err := library.New(root)
		if err != nil {
			return fail(err)
		}
		if command == "import" {
			result, err := catalogue.Import(ctx, source, alias)
			if err != nil {
				return fail(err)
			}
			output = result
		} else {
			entries, err := catalogue.List(ctx)
			if err != nil {
				return fail(err)
			}
			output = entries
		}
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		return fail(err)
	}
	return 0
}

func validateFile(ctx context.Context, path string) (validationResult, error) {
	var result validationResult
	if !strings.EqualFold(filepath.Ext(path), ".cube") {
		return result, fmt.Errorf("validation requires a .cube file")
	}
	f, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return result, err
	}
	if !info.Mode().IsRegular() {
		return result, fmt.Errorf("expected a regular .cube file")
	}
	data, err := lut.LoadBytes(ctx, f)
	if err != nil {
		return result, err
	}
	cube, err := lut.Parse(ctx, bytes.NewReader(data))
	if err != nil {
		return result, err
	}
	packed, err := lut.PackCandidate33(ctx, cube)
	if err != nil {
		return result, err
	}
	sourceHash, packedHash := sha256.Sum256(data), sha256.Sum256(packed)
	return validationResult{Status: "valid_file_hardware_unverified", Title: cube.Title, Size: cube.Size, PointCount: len(cube.Points), SourceSHA256: hex.EncodeToString(sourceHash[:]), CandidateBytes: len(packed), CandidateSHA256: hex.EncodeToString(packedHash[:])}, nil
}
