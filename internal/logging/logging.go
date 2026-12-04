package logging

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

type rotating struct {
	mu   sync.Mutex
	path string
	file *os.File
	size int64
}

func (r *rotating) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.size+int64(len(p)) > 5<<20 {
		if e := r.file.Close(); e != nil {
			return 0, e
		}
		_ = os.Remove(r.path + ".3")
		for i := 2; i >= 1; i-- {
			_ = os.Rename(fmt.Sprintf("%s.%d", r.path, i), fmt.Sprintf("%s.%d", r.path, i+1))
		}
		_ = os.Rename(r.path, r.path+".1")
		f, e := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			return 0, e
		}
		r.file = f
		r.size = 0
	}
	n, e := r.file.Write(p)
	r.size += int64(n)
	return n, e
}
func Setup(path string) (func(), error) {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	info, e := f.Stat()
	if e != nil {
		f.Close()
		return nil, e
	}
	r := &rotating{path: path, file: f, size: info.Size()}
	slog.SetDefault(slog.New(slog.NewJSONHandler(r, nil)))
	return func() { r.mu.Lock(); defer r.mu.Unlock(); _ = r.file.Close() }, nil
}
