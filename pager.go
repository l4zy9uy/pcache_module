package main

import (
	"fmt"
	"os"
)

type Pager struct {
	// --- on-disk file state ---
	file     *os.File // underlying DB file handle (replaces sqlite3_file* fd)
	filename string   // for error messages or logging
	pageSize int64    // bytes per page (i64 pageSize)
	dbSize   uint32   // current number of pages in the file (Pgno dbSize)

	// --- callback to read a page when cache misses ---
	// (replaces the xGet function pointer)
	fetchPage func(pgno uint32) ([]byte, error)
}

func NewPager(path string, pageSize int64) (*Pager, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &Pager{
		file:     f,
		pageSize: pageSize,
		dbSize:   uint32(fi.Size() / pageSize),
	}, nil
}

func (p *Pager) ReadPage(pgno uint32) ([]byte, error) {
	if pgno == 0 || pgno > p.dbSize {
		return nil, fmt.Errorf("page %d out of range 1..%d", pgno, p.dbSize)
	}
	buf := make([]byte, p.pageSize)
	offset := int64(pgno-1) * p.pageSize
	if _, err := p.file.ReadAt(buf, offset); err != nil {
		return nil, err
	}
	return buf, nil
}

func (p *Pager) WritePage(pgno uint32, data []byte) error {
	if int64(len(data)) != p.pageSize {
		return fmt.Errorf("data must be exactly %d bytes", p.pageSize)
	}
	if pgno == 0 {
		return fmt.Errorf("invalid page number: 0")
	}
	offset := int64(pgno-1) * p.pageSize
	if _, err := p.file.WriteAt(data, offset); err != nil {
		return err
	}
	if pgno > p.dbSize {
		p.dbSize = pgno
	}
	return nil
}

func (p *Pager) PageCount() uint32 {
	return p.dbSize
}

// Close the file
func (p *Pager) Close() error {
	return p.file.Close()
}
