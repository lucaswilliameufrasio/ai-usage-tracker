package spool

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var ErrUnowned = errors.New("legacy queue has no confirmed enrollment")

// The first enrollment keeps the original path. The marker binds the queue
// to both the endpoint and the credential, without storing the token itself.
func Bind(path, api, token string, adopt bool) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	legacy, err := legacyPath(path, api)
	if err != nil {
		return "", err
	}
	key := ownerKey(api, token)
	marker := legacy + ".owner"
	if _, err := os.Stat(marker); err == nil {
		return Destination(path, api, token)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if !adopt {
		items, err := Load(legacy)
		if err != nil {
			return "", err
		}
		if len(items) != 0 {
			return "", ErrUnowned
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".queue-owner-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(key); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	// Publish an already complete file without replacing a concurrent owner.
	err = os.Link(tmp.Name(), marker)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return Destination(path, api, token)
}

// A script using flags has no saved configuration to establish the origin
// of pre-upgrade data. Require confirmation before assigning its first owner.
func NeedsLegacyOwner(path, api string) (bool, error) {
	legacy, err := legacyPath(path, api)
	if err != nil {
		return false, err
	}
	_, err = os.Lstat(legacy + ".owner")
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	items, err := Load(legacy)
	return len(items) > 0, err
}

// Hold the descriptor over load, HTTP confirmation and save. Closing it
// releases the OS lock even if the agent exits unexpectedly.
func Lock(path string) (*os.File, error) {
	file, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, fmt.Errorf("queue in use: %w", err)
	}
	return file, nil
}

func ownerKey(api, token string) string {
	return fingerprint(strings.TrimRight(api, "/") + "\x00" + token)
}

func fingerprint(value string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

// Older queues may already be partitioned by URL, but that marker alone
// cannot identify the enrollment that owns the data.
func legacyPath(path, api string) (string, error) {
	owner, err := os.ReadFile(path + ".destination")
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	key := fingerprint(strings.TrimRight(api, "/"))
	if len(owner) != len(key) {
		return "", errors.New("invalid queue destination identifier")
	}
	if string(owner) == key {
		return path, nil
	}
	return path + "." + key, nil
}

func Destination(path, api, token string) (string, error) {
	legacy, err := legacyPath(path, api)
	if err != nil {
		return "", err
	}
	owner, err := os.ReadFile(legacy + ".owner")
	key := ownerKey(api, token)
	if errors.Is(err, os.ErrNotExist) {
		return path + "." + key, nil
	}
	if err != nil {
		return "", err
	}
	if string(owner) == key {
		return legacy, nil
	}
	if len(owner) != len(key) {
		return "", errors.New("invalid queue enrollment identifier")
	}
	return path + "." + key, nil
}
