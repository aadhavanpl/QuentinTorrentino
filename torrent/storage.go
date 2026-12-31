package torrent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileEntry is a file inside a multi-file torrent
type FileEntry struct {
	Path   string // relative to the output directory
	Length int
}

// parseFilePath joins the path of a file entry, rejecting anything that could
// end up outside the output directory
func parseFilePath(value interface{}) (string, error) {
	list, _ := value.([]interface{})
	if len(list) == 0 {
		return "", fmt.Errorf("file entry has no path")
	}
	parts := make([]string, len(list))
	for i, item := range list {
		part, ok := item.(string)
		if !ok || part == "" || part == "." || part == ".." || strings.ContainsAny(part, "/\\\x00") {
			return "", fmt.Errorf("unsafe file path %q", list)
		}
		parts[i] = part
	}
	return filepath.Join(parts...), nil
}

// storage maps the torrent's contiguous bytes onto the files on disk
type storage struct {
	files []storageFile
}

type storageFile struct {
	path   string
	offset int // where the file starts within the torrent
	length int
}

// openStorage prepares the output files at their final size, keeping whatever
// they already contain. It also reports whether there was any existing data
func openStorage(outputPath string, entries []FileEntry, length int) (*storage, bool, error) {
	s := &storage{}
	if len(entries) == 0 {
		s.files = []storageFile{{path: outputPath, length: length}}
	}
	offset := 0
	for _, entry := range entries {
		s.files = append(s.files, storageFile{
			path:   filepath.Join(outputPath, entry.Path),
			offset: offset,
			length: entry.Length,
		})
		offset += entry.Length
	}

	// Check every file before touching any of them
	hasData := false
	for _, f := range s.files {
		info, err := os.Stat(f.path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		if !info.Mode().IsRegular() {
			return nil, false, fmt.Errorf("%s exists and is not a regular file", f.path)
		}
		if info.Size() > int64(f.length) {
			return nil, false, fmt.Errorf("%s exists and is larger than the file in the torrent, refusing to overwrite it", f.path)
		}
		hasData = hasData || info.Size() > 0
	}

	for _, f := range s.files {
		if err := f.allocate(); err != nil {
			return nil, false, err
		}
	}
	return s, hasData, nil
}

func (f storageFile) allocate() error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(f.path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	if err := file.Truncate(int64(f.length)); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// readAt fills buf with the torrent's bytes starting at offset
func (s *storage) readAt(buf []byte, offset int) error {
	return s.forEachFile(buf, offset, os.O_RDONLY, func(file *os.File, part []byte, at int64) error {
		_, err := file.ReadAt(part, at)
		return err
	})
}

// writeAt writes buf as the torrent's bytes starting at offset
func (s *storage) writeAt(buf []byte, offset int) error {
	return s.forEachFile(buf, offset, os.O_WRONLY, func(file *os.File, part []byte, at int64) error {
		_, err := file.WriteAt(part, at)
		return err
	})
}

// forEachFile splits buf over the files it covers. Files are opened as needed,
// since a torrent can have more files than we're allowed to keep open
func (s *storage) forEachFile(buf []byte, offset, flag int, fn func(file *os.File, part []byte, at int64) error) error {
	for _, f := range s.files {
		begin := max(offset, f.offset)
		end := min(offset+len(buf), f.offset+f.length)
		if begin >= end {
			continue
		}
		file, err := os.OpenFile(f.path, flag, 0)
		if err != nil {
			return err
		}
		err = fn(file, buf[begin-offset:end-offset], int64(begin-f.offset))
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}
