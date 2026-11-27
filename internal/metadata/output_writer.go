package metadata

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var ErrOutputWriterConflict = errors.New("Zamknij Blackmagic Converters Setup, aby zmienić wyjścia LUT.")

// Setup's open device panel keeps a snapshot and Cancel writes it back, undoing
// changes made by another client. Exclude the entire app rather than guessing
// whether its device panel is open. Read-only access remains available.
func checkOutputWriter(ctx context.Context, processes func() ([]string, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	names, err := processes()
	if err != nil {
		return fmt.Errorf("Nie można sprawdzić, czy Converters Setup jest zamknięty: %w", err)
	}
	for _, name := range names {
		if strings.EqualFold(name, "Blackmagic Converters Setup.exe") {
			return ErrOutputWriterConflict
		}
	}
	return ctx.Err()
}
