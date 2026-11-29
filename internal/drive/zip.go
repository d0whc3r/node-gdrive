package drive

import (
	"archive/zip"
	"compress/flate"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// CompressFiles creates a ZIP archive in a private 0700 temporary directory.
func CompressFiles(files []string, outputName string, compressionLevel int, followSymlinks bool, onWarn func(string, ...any), tag string) (string, string, error) {
	safeName, err := SanitizeFilename(outputName, tag)
	if err != nil {
		return "", "", err
	}
	tempDir, err := CreatePrivateTempDir("node-gdrive-")
	if err != nil {
		return "", "", fmt.Errorf("%s create temp dir: %w", tag, err)
	}

	zipPath := filepath.Join(tempDir, safeName)
	outFile, err := os.OpenFile(zipPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return "", "", fmt.Errorf("%s create zip file: %w", tag, err)
	}

	zw := zip.NewWriter(outFile)
	if compressionLevel >= flate.NoCompression && compressionLevel <= flate.BestCompression {
		level := compressionLevel
		zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
			return flate.NewWriter(out, level)
		})
	}

	cleanup := func() {
		_ = zw.Close()
		_ = outFile.Close()
		_ = os.RemoveAll(tempDir)
	}

	addFile := func(srcPath, archiveName string, info os.FileInfo) error {
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(archiveName)
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(srcPath)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		_, err = io.Copy(w, f)
		return err
	}

	for _, file := range files {
		lstat, err := os.Lstat(file)
		if err != nil {
			cleanup()
			return "", "", err
		}
		isSymlink := lstat.Mode()&os.ModeSymlink != 0
		if isSymlink && !followSymlinks {
			if onWarn != nil {
				onWarn("%s Skipping symlink: %s", tag, file)
			}
			continue
		}
		stat := lstat
		if isSymlink {
			stat, err = os.Stat(file)
			if err != nil {
				cleanup()
				return "", "", err
			}
		}

		if stat.IsDir() {
			base := filepath.Base(file)
			err = filepath.WalkDir(file, func(p string, d os.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.IsDir() {
					return nil
				}
				if d.Type()&os.ModeSymlink != 0 && !followSymlinks {
					return nil
				}
				info, statErr := os.Stat(p)
				if statErr != nil {
					return statErr
				}
				rel, relErr := filepath.Rel(file, p)
				if relErr != nil {
					return relErr
				}
				return addFile(p, filepath.Join(base, rel), info)
			})
			if err != nil {
				cleanup()
				return "", "", err
			}
		} else {
			if err := addFile(file, filepath.Base(file), stat); err != nil {
				cleanup()
				return "", "", err
			}
		}
	}

	if err := zw.Close(); err != nil {
		_ = outFile.Close()
		_ = os.RemoveAll(tempDir)
		return "", "", err
	}
	if err := outFile.Close(); err != nil {
		_ = os.RemoveAll(tempDir)
		return "", "", err
	}
	return zipPath, tempDir, nil
}
