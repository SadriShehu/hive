package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const adminTimeout = 5 * time.Second

func (s *Server) guardAdmin(w http.ResponseWriter, r *http.Request, local bool, next http.Handler) {
	key, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !local || !bearer || !sameText(key, s.adminKey) {
		writeError(w, http.StatusForbidden, codeForbidden, "this call is for the hive serve commands on the machine itself")
		return
	}
	next.ServeHTTP(w, r)
}

type PairOffer struct {
	Code      string `json:"code"`
	Link      string `json:"link"`
	ExpiresAt int64  `json:"expires_at"`
	Public    bool   `json:"public"`
}

func (s *Server) handleAdminPair(w http.ResponseWriter, r *http.Request) {
	code, expires, err := s.access.newCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	base, public := "http://"+r.Host, false
	if host, _ := s.access.public(); host != "" {
		base, public = "https://"+host, true
	}
	writeJSON(w, http.StatusOK, PairOffer{Code: code, Link: base + "/pair?code=" + code, ExpiresAt: expires.UnixMilli(), Public: public})
}

type DeviceInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	PairedAt int64  `json:"paired_at"`
}

func (s *Server) handleAdminDevices(w http.ResponseWriter, r *http.Request) {
	out := []DeviceInfo{}
	for _, d := range s.access.devices() {
		out = append(out, DeviceInfo{ID: d.ID, Name: d.Name, PairedAt: d.PairedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

type revokeRequest struct {
	ID string `json:"id"`
}

func (s *Server) handleAdminRevoke(w http.ResponseWriter, r *http.Request) {
	var req revokeRequest
	if !readJSON(w, r, &req) {
		return
	}
	device, err := s.access.revoke(req.ID)
	if err != nil {
		writeError(w, http.StatusNotFound, codeNotFound, err.Error())
		return
	}
	s.dropStreams(device.ID)
	s.logf("web: revoked device %s %q", device.ID, device.Name)
	writeJSON(w, http.StatusOK, DeviceInfo{ID: device.ID, Name: device.Name, PairedAt: device.PairedAt})
}

type Admin struct {
	State  State
	Client *http.Client
}

func NewAdmin(state State) Admin {
	return Admin{State: state, Client: &http.Client{Timeout: adminTimeout}}
}

func (a Admin) Pair() (PairOffer, error) {
	var offer PairOffer
	return offer, a.call(http.MethodPost, "/admin/pair", struct{}{}, &offer)
}

func (a Admin) Devices() ([]DeviceInfo, error) {
	var devices []DeviceInfo
	return devices, a.call(http.MethodGet, "/admin/devices", nil, &devices)
}

func (a Admin) Revoke(id string) (DeviceInfo, error) {
	var device DeviceInfo
	return device, a.call(http.MethodPost, "/admin/revoke", revokeRequest{ID: id}, &device)
}

func (a Admin) call(method, path string, body, into any) error {
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequest(method, a.State.URL()+path, &payload)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.State.AdminKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.Client.Do(req)
	if err != nil {
		return fmt.Errorf("hive serve at %s doesn't answer: %w", a.State.URL(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var failure errorReply
		if json.NewDecoder(resp.Body).Decode(&failure) == nil && failure.Error != "" {
			return errors.New(failure.Error)
		}
		return fmt.Errorf("hive serve answered %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}
