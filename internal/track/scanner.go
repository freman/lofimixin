package track

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

type Track struct {
	ID       string
	Filename string
	AbsPath  string
}

func Scan(dir string) ([]Track, error) {
	var tracks []Track

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".mp3") {
			return nil
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(abs))
		id := fmt.Sprintf("%x", sum[:4]) // first 8 hex chars = 4 bytes
		tracks = append(tracks, Track{
			ID:       id,
			Filename: filepath.Base(abs),
			AbsPath:  abs,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	return tracks, nil
}
