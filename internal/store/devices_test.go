package store

import (
	"errors"
	"strings"
	"testing"
)

func TestPairingADevice(t *testing.T) {
	s, _ := open(t)
	p, err := s.StartPairing("Desktop")
	if err != nil || len(p.ID) != 32 || len(p.Code) != 9 || p.Code[4] != '-' {
		t.Fatalf("StartPairing = %+v, %v", p, err)
	}
	for _, r := range strings.ReplaceAll(p.Code, "-", "") {
		if !strings.ContainsRune(codeLetters, r) {
			t.Errorf("the code %s has %q, which is not a consonant", p.Code, r)
		}
	}
	if w, err := s.WaitingPairing(strings.ToLower(p.Code)); err != nil || w.Name != "Desktop" || w.Code != p.Code {
		t.Errorf("WaitingPairing = %+v, %v", w, err)
	}
	if _, err := s.ClaimPairing(p.ID); !errors.Is(err, ErrPending) {
		t.Errorf("claiming before approval = %v", err)
	}
	if _, err := s.ApprovePairing("ZZZZ-ZZZZ"); err == nil {
		t.Error("an unknown code was approved")
	}
	d, err := s.ApprovePairing(strings.ToLower(strings.ReplaceAll(p.Code, "-", "")))
	if err != nil || d.Name != "Desktop" {
		t.Fatalf("ApprovePairing = %+v, %v", d, err)
	}
	if _, err := s.ApprovePairing(p.Code); err == nil {
		t.Error("a code was approved twice")
	}
	if _, err := s.WaitingPairing(p.Code); err == nil {
		t.Error("an approved code still waits")
	}
	token, err := s.ClaimPairing(p.ID)
	if err != nil || !strings.HasPrefix(token, "kamar_") {
		t.Fatalf("ClaimPairing = %q, %v", token, err)
	}
	if _, err := s.ClaimPairing(p.ID); err == nil {
		t.Error("a token was claimed twice")
	}
	got, err := s.DeviceByToken(token)
	if err != nil || got.ID != d.ID || got.Seen.IsZero() {
		t.Errorf("DeviceByToken = %+v, %v", got, err)
	}
	if _, err := s.DeviceByToken(token + "x"); err == nil {
		t.Error("a wrong token found a device")
	}
	if all, _ := s.Devices(); len(all) != 1 {
		t.Errorf("Devices = %+v", all)
	}
	if err := s.RemoveDevice(d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeviceByToken(token); err == nil {
		t.Error("an unpaired device's token still works")
	}
	var raw string
	s.db.QueryRow(`SELECT token_hash FROM devices`).Scan(&raw)
	if strings.Contains(raw, token) {
		t.Error("the token is kept as it is")
	}
}

func TestOnlyAFewDevicesWaitToBePairedAtOnce(t *testing.T) {
	s, _ := open(t)
	var last Pairing
	for i := range MaxWaiting {
		p, err := s.StartPairing("device")
		if err != nil {
			t.Fatalf("pairing %d: %v", i, err)
		}
		last = p
	}
	if _, err := s.StartPairing("one more"); !errors.Is(err, ErrTooManyWaiting) {
		t.Fatalf("one more than MaxWaiting: %v", err)
	}
	if _, err := s.ApprovePairing(last.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartPairing("one more"); err != nil {
		t.Errorf("after one was approved: %v", err)
	}
}
