package library

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lutmanager/internal/lut"
	"lutmanager/internal/testfixture"
)

func TestValidateReparsesContentsAndChecksTitle(t *testing.T) {
	for _, data := range []string{"LUT_3D_SIZE 33\n0 0 0\n", testfixture.Identity33()} {
		l, err := New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		id := hash([]byte(data))
		// Consistent SHA and metadata are insufficient: content must parse too.
		e := Entry{SchemaVersion: 1, SHA256: id, Alias: "Synthetic", Title: "Wrong title", Size: lut.Size, PointCount: lut.PointCount, ByteCount: len(data), SourceName: "synthetic.cube", ImportedAt: time.Now().UTC()}
		meta, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		for path, raw := range map[string][]byte{l.cubePath(id): []byte(data), l.metadataPath(id): meta} {
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := l.Get(context.Background(), id); err != nil {
			t.Fatalf("fixture should pass hash-only check: %v", err)
		}
		if _, err := l.Validate(context.Background(), id); err == nil {
			t.Fatal("invalid syntax or title accepted")
		}
	}
}
