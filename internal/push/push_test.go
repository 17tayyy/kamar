package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The example of RFC 8291, section 5 and appendix A.
const (
	rfcPlain   = "V2hlbiBJIGdyb3cgdXAsIEkgd2FudCB0byBiZSBhIHdhdGVybWVsb24"
	rfcASPriv  = "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"
	rfcUAPub   = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	rfcUAPriv  = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"
	rfcSalt    = "DGv6ra1nlYgDCS1FRnbzlw"
	rfcAuth    = "BTBZMqHH6r4Tts7J_aSIgg"
	rfcEncoded = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	rfcHeader  = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"
)

func must(t *testing.T, s string) []byte {
	t.Helper()
	b, err := unb64(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEncryptIsTheRFCsExample(t *testing.T) {
	local, err := ecdh.P256().NewPrivateKey(must(t, rfcASPriv))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt(Subscription{P256dh: rfcUAPub, Auth: rfcAuth}, must(t, rfcPlain), must(t, rfcSalt), local)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got, must(t, rfcHeader)) {
		t.Fatalf("the header is not the RFC's:\n got %s", b64(got[:86]))
	}
	if b64(got) != rfcEncoded {
		t.Fatalf("not the RFC's message:\n got %s\nwant %s", b64(got), rfcEncoded)
	}
}

// decrypt is what the device does with a message.
func decrypt(t *testing.T, body []byte, private *ecdh.PrivateKey, auth []byte) []byte {
	t.Helper()
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if rs != 4096 {
		t.Fatalf("record size %d", rs)
	}
	senderKey := body[21 : 21+idlen]
	sender, err := ecdh.P256().NewPublicKey(senderKey)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := private.ECDH(sender)
	if err != nil {
		t.Fatal(err)
	}
	info := append(append([]byte("WebPush: info\x00"), private.PublicKey().Bytes()...), senderKey...)
	mac := hmac.New(sha256.New, auth)
	mac.Write(shared)
	ikm, _ := hkdf.Expand(sha256.New, mac.Sum(nil), string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if plain[len(plain)-1] != 2 {
		t.Fatal("the last record does not end in 2")
	}
	return plain[:len(plain)-1]
}

func TestSendReachesTheDeviceSignedAndSealed(t *testing.T) {
	keys, err := LoadKeys(filepath.Join(t.TempDir(), "push", "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	device, err := ecdh.P256().NewPrivateKey(must(t, rfcUAPriv))
	if err != nil {
		t.Fatal(err)
	}
	auth := must(t, rfcAuth)

	var got []byte
	var head http.Header
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		head = r.Header
		body, _ := io.ReadAll(r.Body)
		got = decrypt(t, body, device, auth)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	s := &Sender{Keys: keys, Contact: "mailto:someone@example.org", Client: srv.Client()}
	sub := Subscription{Endpoint: srv.URL + "/push/abc", P256dh: rfcUAPub, Auth: rfcAuth}
	if err := s.Send(context.Background(), sub, Message{Payload: []byte(`{"title":"hi"}`), TTL: time.Hour, Urgency: "high"}); err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"title":"hi"}` {
		t.Fatalf("the device read %q", got)
	}
	if head.Get("Content-Encoding") != "aes128gcm" || head.Get("TTL") != "3600" || head.Get("Urgency") != "high" {
		t.Fatalf("headers: %v", head)
	}

	auth2 := head.Get("Authorization")
	if !strings.HasPrefix(auth2, "vapid t=") || !strings.HasSuffix(auth2, ", k="+keys.Public()) {
		t.Fatalf("authorization: %q", auth2)
	}
	token := strings.TrimSuffix(strings.TrimPrefix(auth2, "vapid t="), ", k="+keys.Public())
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token %q", token)
	}
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(must(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Aud != srv.URL || claims.Sub != "mailto:someone@example.org" || claims.Exp < time.Now().Add(time.Hour).Unix() {
		t.Fatalf("claims %+v", claims)
	}
	sig := must(t, parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	pub := &keys.private.PublicKey
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("the token is not signed with the server's key")
	}
}

func TestSendSaysWhatThePushServiceSaid(t *testing.T) {
	keys, err := LoadKeys(filepath.Join(t.TempDir(), "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	status, body := http.StatusGone, ""
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer srv.Close()
	s := &Sender{Keys: keys, Client: srv.Client()}
	sub := Subscription{Endpoint: srv.URL, P256dh: rfcUAPub, Auth: rfcAuth}
	if err := s.Send(context.Background(), sub, Message{Payload: []byte("x")}); !errors.Is(err, ErrGone) {
		t.Fatalf("a gone subscription: %v", err)
	}
	status, body = http.StatusForbidden, `{"reason":"BadJwtToken"}`
	if err := s.Send(context.Background(), sub, Message{Payload: []byte("x")}); err == nil || !strings.HasSuffix(err.Error(), ": BadJwtToken") {
		t.Fatalf("a refused message: %v", err)
	}
	if err := s.Send(context.Background(), Subscription{Endpoint: "http://example.org/x", P256dh: rfcUAPub, Auth: rfcAuth}, Message{}); err == nil {
		t.Fatal("sent to a push service without TLS")
	}
}

func TestKeysAreMadeOnceAndKeptPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key.pem")
	a, err := LoadKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	if a.Public() != b.Public() {
		t.Fatal("the keys changed when read again")
	}
	if len(must(t, a.Public())) != 65 {
		t.Fatalf("the public key is not an uncompressed point: %s", a.Public())
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("the key file is %v", info.Mode().Perm())
	}
}
