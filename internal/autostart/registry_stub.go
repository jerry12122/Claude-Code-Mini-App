//go:build !windows

package autostart

func (s Store) readRun() (string, error) { return "", ErrUnsupported }

func (s Store) writeRun(string) error { return ErrUnsupported }

func (s Store) deleteRun() error { return ErrUnsupported }

func (s Store) readApproved() ([]byte, bool, error) { return nil, false, ErrUnsupported }

func (s Store) deleteApproved() error { return ErrUnsupported }
