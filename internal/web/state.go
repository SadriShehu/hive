package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/sadrishehu/hive/internal/proc"
)

const (
	StateFile   = "serve.json"
	privateFile = 0o600
)

type State struct {
	PID       int    `json:"pid"`
	Addr      string `json:"addr"`
	Version   string `json:"version"`
	StartedAt int64  `json:"started_at"`
	AdminKey  string `json:"admin_key"`
}

func (s State) URL() string { return "http://" + s.Addr }

func StatePath(dataDir string) string { return filepath.Join(dataDir, StateFile) }

func WriteState(path string, s State) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(path, data)
}

func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(privateFile); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func ReadState(path string) (State, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}, false, err
	}
	return s, true, nil
}

func RunningState(path string) (State, bool, error) {
	s, found, err := ReadState(path)
	if err != nil || !found {
		return State{}, false, err
	}
	if !processAlive(s.PID) || !IsServeProcess(s.PID) {
		os.Remove(path)
		return State{}, false, nil
	}
	return s, true, nil
}

func RemoveState(path string, pid int) {
	if s, found, err := ReadState(path); err == nil && found && s.PID == pid {
		os.Remove(path)
	}
}

var IsServeProcess = func(pid int) bool {
	table, err := proc.Snapshot()
	if err != nil {
		return false
	}
	p, ok := table[pid]
	if !ok {
		return false
	}
	self, _ := os.Executable()
	return p.Name() == filepath.Base(self) && slices.Contains(p.Argv(), "serve")
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func newSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
