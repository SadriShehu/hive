package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	AccessFile     = "web.json"
	pairCodeLife   = 5 * time.Minute
	pairCodeLength = 8
	pairAlphabet   = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	failedPairsMax = 5
	failedPairsFor = time.Minute
	deviceNameMax  = 60
	deviceLife     = 90 * 24 * time.Hour
)

var (
	errWrongCode   = errors.New("that code is wrong, used or older than 5 minutes; `hive serve pair` prints a new one")
	errTooManyTrys = errors.New("too many wrong codes; wait a minute, then try again")
)

type Device struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Hash       string `json:"hash"`
	SecretHash string `json:"secret_hash,omitempty"`
	PairedAt   int64  `json:"paired_at"`
}

type accessFile struct {
	Host    string   `json:"host,omitempty"`
	Login   string   `json:"login,omitempty"`
	Devices []Device `json:"devices"`
}

type pairCode struct {
	hash    string
	expires time.Time
}

type access struct {
	path string
	now  func() time.Time

	mu     sync.Mutex
	file   accessFile
	codes  []pairCode
	failed []time.Time
}

func AccessPath(dataDir string) string { return filepath.Join(dataDir, AccessFile) }

func openAccess(path string, now func() time.Time) (*access, error) {
	a := &access{path: path, now: now}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &a.file); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return a, nil
}

func (a *access) save() error {
	data, err := json.MarshalIndent(a.file, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(a.path, data)
}

func (a *access) setPublic(host, login string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	changed := false
	if host != "" && normalHost(host) != a.file.Host {
		a.file.Host, changed = normalHost(host), true
	}
	if login != "" && login != a.file.Login {
		a.file.Login, changed = login, true
	}
	if !changed {
		return nil
	}
	return a.save()
}

func (a *access) public() (host, login string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.file.Host, a.file.Login
}

func normalHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
	host = strings.TrimSuffix(host, "/")
	host = strings.TrimSuffix(host, ":443")
	return strings.TrimSuffix(host, ".")
}

func hashOf(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func sameText(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func (a *access) newCode() (string, time.Time, error) {
	code, err := randomCode()
	if err != nil {
		return "", time.Time{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dropOldCodes()
	expires := a.now().Add(pairCodeLife)
	a.codes = append(a.codes, pairCode{hash: hashOf(code), expires: expires})
	return code[:pairCodeLength/2] + "-" + code[pairCodeLength/2:], expires, nil
}

func randomCode() (string, error) {
	secret, err := newSecret()
	if err != nil {
		return "", err
	}
	raw, _ := hex.DecodeString(secret)
	code := make([]byte, pairCodeLength)
	for i := range code {
		code[i] = pairAlphabet[int(raw[i])%len(pairAlphabet)]
	}
	return string(code), nil
}

func (a *access) dropOldCodes() {
	now := a.now()
	kept := a.codes[:0]
	for _, c := range a.codes {
		if c.expires.After(now) {
			kept = append(kept, c)
		}
	}
	a.codes = kept
}

func cleanCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
}

type credentials struct {
	cookie string
	secret string
}

func newCredentials() (credentials, error) {
	cookie, err := newSecret()
	if err != nil {
		return credentials{}, err
	}
	secret, err := newSecret()
	if err != nil {
		return credentials{}, err
	}
	return credentials{cookie: cookie, secret: secret}, nil
}

type pairing struct {
	issued   credentials
	device   Device
	replaced []Device
}

func (a *access) pair(code, name, cookieOfTheBrowser string) (pairing, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tooManyFailures() {
		return pairing{}, errTooManyTrys
	}
	a.dropOldCodes()
	a.dropOldDevicesLocked()
	hash := hashOf(cleanCode(code))
	at := -1
	for i, c := range a.codes {
		if sameText(c.hash, hash) {
			at = i
		}
	}
	if at < 0 {
		a.failed = append(a.failed, a.now())
		return pairing{}, errWrongCode
	}
	a.codes = append(a.codes[:at], a.codes[at+1:]...)
	issued, err := newCredentials()
	if err != nil {
		return pairing{}, err
	}
	cookieHash := hashOf(issued.cookie)
	device := Device{ID: cookieHash[:6], Name: deviceName(name), Hash: cookieHash,
		SecretHash: hashOf(issued.secret), PairedAt: a.now().UnixMilli()}
	before := a.file.Devices
	kept, replaced := splitByCookie(before, cookieOfTheBrowser)
	a.file.Devices = append(kept, device)
	if err := a.save(); err != nil {
		a.file.Devices = before
		return pairing{}, err
	}
	return pairing{issued: issued, device: device, replaced: replaced}, nil
}

func splitByCookie(devices []Device, cookie string) (others, ofTheCookie []Device) {
	hash := hashOf(cookie)
	others = make([]Device, 0, len(devices)+1)
	for _, d := range devices {
		if cookie != "" && sameText(d.Hash, hash) {
			ofTheCookie = append(ofTheCookie, d)
			continue
		}
		others = append(others, d)
	}
	return others, ofTheCookie
}

func (d Device) endsAt() time.Time { return time.UnixMilli(d.PairedAt).Add(deviceLife) }

func (a *access) lifeLeft(d Device) time.Duration { return d.endsAt().Sub(a.now()) }

func (a *access) dropOldDevicesLocked() {
	kept := make([]Device, 0, len(a.file.Devices))
	for _, d := range a.file.Devices {
		if a.lifeLeft(d) > 0 {
			kept = append(kept, d)
		}
	}
	if len(kept) == len(a.file.Devices) {
		return
	}
	a.file.Devices = kept
	a.save()
}

func (d Device) holdsSecret(secret string) bool {
	if secret == "" || d.SecretHash == "" {
		return false
	}
	return sameText(d.SecretHash, hashOf(secret))
}

func deviceName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "a device"
	}
	if runes := []rune(name); len(runes) > deviceNameMax {
		name = string(runes[:deviceNameMax])
	}
	return name
}

func (a *access) tooManyFailures() bool {
	since := a.now().Add(-failedPairsFor)
	kept := a.failed[:0]
	for _, at := range a.failed {
		if at.After(since) {
			kept = append(kept, at)
		}
	}
	a.failed = kept
	return len(a.failed) >= failedPairsMax
}

func (a *access) deviceOf(cookie string) (Device, bool) {
	if cookie == "" {
		return Device{}, false
	}
	hash := hashOf(cookie)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dropOldDevicesLocked()
	for _, d := range a.file.Devices {
		if sameText(d.Hash, hash) {
			return d, true
		}
	}
	return Device{}, false
}

func (a *access) devices() []Device {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dropOldDevicesLocked()
	return append([]Device(nil), a.file.Devices...)
}

func (a *access) revoke(id string) (Device, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, d := range a.file.Devices {
		if d.ID != id {
			continue
		}
		before := append([]Device(nil), a.file.Devices...)
		a.file.Devices = append(a.file.Devices[:i], a.file.Devices[i+1:]...)
		if err := a.save(); err != nil {
			a.file.Devices = before
			return Device{}, err
		}
		return d, nil
	}
	return Device{}, fmt.Errorf("no paired device %q; `hive serve devices` lists them", id)
}
