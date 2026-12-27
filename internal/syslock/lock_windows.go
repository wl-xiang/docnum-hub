//go:build windows

package syslock

import (
	"os"

	"golang.org/x/sys/windows"
)

type Locker struct {
	file *os.File
	ov   windows.Overlapped
}

func Acquire(path string) (*Locker, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	ov := &windows.Overlapped{}
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ov)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &Locker{file: f}, nil
}

func (l *Locker) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	_ = windows.UnlockFileEx(windows.Handle(l.file.Fd()), 0, 1, 0, &l.ov)
	err := l.file.Close()
	l.file = nil
	return err
}
