package explore

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// HarvestTo stores a minimized case in a trusted, private fixture directory.
// Identical cases share a file across seeds. The seed isn't needed on replay.
func (c Config) HarvestTo(ctx context.Context, failed Report, dir string) (string, error) {
	if dir == "" {
		return "", errors.New("missing regression directory")
	}
	test, err := c.Harvest(ctx, failed)
	if err != nil {
		return "", err
	}
	test.Trace.Seed = 0
	data, err := json.MarshalIndent(test, "", "  ")
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".recording-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	name := filepath.Join(dir, fmt.Sprintf("case-%x.json", sha256.Sum256(data)))
	// Publish only a complete file and never overwrite an existing case.
	if err = os.Link(f.Name(), name); err != nil {
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		existing, readErr := os.ReadFile(name)
		if readErr != nil {
			return "", readErr
		}
		if string(existing) != string(data) {
			return "", errors.New("changed regression file")
		}
	}
	return name, nil
}

// CheckRegressions replays a nonempty suite in filename order. Pass
// os.DirFS(dir) or an embedded filesystem containing reviewed test data.
func (c Config) CheckRegressions(ctx context.Context, dir fs.FS) error {
	names, err := fs.Glob(dir, "case-*.json")
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("empty regression suite")
	}
	for _, name := range names {
		b, err := fs.ReadFile(dir, name)
		if err != nil {
			return err
		}
		var test Regression
		if err = json.Unmarshal(b, &test); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err = test.Check(ctx, c); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}
