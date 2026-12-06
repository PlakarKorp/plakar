package signify

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gosignify "github.com/PlakarKorp/go-signify"
	"github.com/PlakarKorp/pkg"
)

// signedArtifact generates a fresh keypair and an embedded signature over a
// SHA256 checksum line for name/content, mirroring what sumsign produces.
func signedArtifact(t *testing.T, name string, content []byte) (*gosignify.PublicKey, *gosignify.SecretKey, []byte) {
	t.Helper()

	pk, sk, err := gosignify.GenerateKey("test key")
	if err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256(content)
	msg := []byte(fmt.Sprintf("SHA256 (%s) = %s\n", name, hex.EncodeToString(sum[:])))

	sig, err := sk.SignEmbedded(msg, "verify with test.pub").Marshal()
	if err != nil {
		t.Fatal(err)
	}

	return pk, sk, sig
}

func storeFor(t *testing.T, pk *gosignify.PublicKey, scopes ...string) *TrustStore {
	t.Helper()

	parsed := make([]*Scope, 0, len(scopes))
	for _, s := range scopes {
		parsed = append(parsed, mustScope(t, s))
	}

	return NewTrustStore(&TrustedKey{Name: "test", Key: pk, Scopes: parsed})
}

func TestVerifyGeneratedSignature(t *testing.T) {
	content := []byte("hello package\n")
	pk, _, sig := signedArtifact(t, "pkg.ptar", content)

	res, err := NewVerifier(storeFor(t, pk, testOrigin)).
		VerifyArtifact(testOrigin, "pkg.ptar", sig, bytes.NewReader(content))
	if err != nil {
		t.Fatalf("VerifyArtifact: %v", err)
	}

	sum := sha256.Sum256(content)
	if !strings.EqualFold(res.Digest, hex.EncodeToString(sum[:])) {
		t.Errorf("digest = %s, want %x", res.Digest, sum)
	}
	if res.Key.Name != "test" || res.Filename != "pkg.ptar" {
		t.Errorf("unexpected result %+v", res)
	}
}

// Changing the signed checksum list after signing must break the signature:
// otherwise an attacker could point a valid signature at a different digest.
func TestVerifyRejectsTamperedMessage(t *testing.T) {
	content := []byte("hello package\n")
	pk, _, sig := signedArtifact(t, "pkg.ptar", content)

	evil := []byte("evil package\n")
	evilSum := sha256.Sum256(evil)

	parsed, err := gosignify.ParseSignature(sig)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Message = []byte(fmt.Sprintf("SHA256 (pkg.ptar) = %x\n", evilSum))
	tampered, err := parsed.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	_, err = NewVerifier(storeFor(t, pk, testOrigin)).
		VerifyArtifact(testOrigin, "pkg.ptar", tampered, bytes.NewReader(evil))
	if !errors.Is(err, gosignify.ErrBadSignature) {
		t.Errorf("got %v, want ErrBadSignature", err)
	}
}

func TestVerifyRejectsTamperedSignatureBytes(t *testing.T) {
	content := []byte("hello package\n")
	pk, _, sig := signedArtifact(t, "pkg.ptar", content)

	parsed, err := gosignify.ParseSignature(sig)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Sig[0] ^= 0xff
	tampered, err := parsed.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	_, err = NewVerifier(storeFor(t, pk, testOrigin)).
		VerifyArtifact(testOrigin, "pkg.ptar", tampered, bytes.NewReader(content))
	if !errors.Is(err, gosignify.ErrBadSignature) {
		t.Errorf("got %v, want ErrBadSignature", err)
	}
}

// A trusted key that claims the signature's key number but holds a different
// ed25519 key must not verify it: the key number is a selector, not proof.
func TestVerifyRejectsWrongKeyWithSameKeyNum(t *testing.T) {
	content := []byte("hello package\n")
	pk, _, sig := signedArtifact(t, "pkg.ptar", content)

	impostor, _, err := gosignify.GenerateKey("impostor")
	if err != nil {
		t.Fatal(err)
	}
	impostor.KeyNum = pk.KeyNum

	_, err = NewVerifier(storeFor(t, impostor, testOrigin)).
		VerifyArtifact(testOrigin, "pkg.ptar", sig, bytes.NewReader(content))
	if !errors.Is(err, gosignify.ErrBadSignature) {
		t.Errorf("got %v, want ErrBadSignature", err)
	}
	if err != nil && !strings.Contains(err.Error(), "test") {
		t.Errorf("error should name the key that failed, got %v", err)
	}
}

func TestVerifyRejectsMalformedSignature(t *testing.T) {
	pk, _, _ := signedArtifact(t, "pkg.ptar", []byte("x"))
	v := NewVerifier(storeFor(t, pk, testOrigin))

	for name, sig := range map[string][]byte{
		"garbage":       []byte("not a signature at all"),
		"bad base64":    []byte("untrusted comment: x\n!!!!\n"),
		"short payload": []byte("untrusted comment: x\nRWRkZWFk\n"),
	} {
		t.Run(name, func(t *testing.T) {
			res, err := v.VerifyArtifact(testOrigin, "pkg.ptar", sig, strings.NewReader("x"))
			if err == nil {
				t.Fatalf("malformed signature accepted: %+v", res)
			}
			if res != nil {
				t.Errorf("result should be nil on error, got %+v", res)
			}
		})
	}
}

// A genuinely signed message that is not a checksum list cannot bind any file.
func TestVerifyRejectsMalformedSignedChecksum(t *testing.T) {
	pk, sk, err := gosignify.GenerateKey("k")
	if err != nil {
		t.Fatal(err)
	}
	sig, err := sk.SignEmbedded([]byte("this is not a checksum line\n"), "c").Marshal()
	if err != nil {
		t.Fatal(err)
	}

	_, err = NewVerifier(storeFor(t, pk, testOrigin)).
		VerifyArtifact(testOrigin, "pkg.ptar", sig, strings.NewReader("x"))
	if !errors.Is(err, gosignify.ErrMalformedChecksum) {
		t.Errorf("got %v, want ErrMalformedChecksum", err)
	}
}

// Verify is the pkg.Verifier entry point: rejections must wrap
// pkg.ErrUnverified and still expose the specific cause.
func TestVerifierImplementsPkgVerifier(t *testing.T) {
	content := []byte("hello package\n")
	pk, _, sig := signedArtifact(t, "pkg.ptar", content)

	var v pkg.Verifier = NewVerifier(storeFor(t, pk, testOrigin))

	art := &pkg.Artifact{Filename: "pkg.ptar", Origin: testOrigin, Signature: sig}
	if err := v.Verify(art, bytes.NewReader(content)); err != nil {
		t.Fatalf("Verify genuine: %v", err)
	}

	err := v.Verify(art, strings.NewReader("tampered"))
	if !errors.Is(err, pkg.ErrUnverified) {
		t.Errorf("got %v, want pkg.ErrUnverified", err)
	}
	if !errors.Is(err, gosignify.ErrDigestMismatch) {
		t.Errorf("got %v, want it to wrap ErrDigestMismatch", err)
	}
	if !strings.Contains(err.Error(), "pkg.ptar") {
		t.Errorf("error should name the artifact: %v", err)
	}

	unsigned := &pkg.Artifact{Filename: "pkg.ptar", Origin: testOrigin}
	err = v.Verify(unsigned, bytes.NewReader(content))
	if !errors.Is(err, pkg.ErrUnverified) || !errors.Is(err, ErrUnsigned) {
		t.Errorf("unsigned: got %v, want ErrUnverified wrapping ErrUnsigned", err)
	}

	other := &pkg.Artifact{Filename: "pkg.ptar", Origin: "https://evil.example/", Signature: sig}
	err = v.Verify(other, bytes.NewReader(content))
	if !errors.Is(err, pkg.ErrUnverified) || !errors.Is(err, ErrNoTrustedKey) {
		t.Errorf("out of scope: got %v, want ErrUnverified wrapping ErrNoTrustedKey", err)
	}
}

func TestSigner(t *testing.T) {
	pk, _, sig := signedArtifact(t, "pkg.ptar", []byte("x"))

	// A key with no scopes is authorised for nothing, but Signer must
	// still name it: it reports who signed, not whether it is trusted.
	store := NewTrustStore(&TrustedKey{Name: "rotated-out", Key: pk})
	v := NewVerifier(store)

	if got := v.Signer(nil); got != "" {
		t.Errorf("Signer(nil) = %q, want empty", got)
	}
	if got := v.Signer([]byte("garbage")); got != "unreadable signature" {
		t.Errorf("Signer(garbage) = %q", got)
	}
	if got := v.Signer(sig); got != "rotated-out" {
		t.Errorf("Signer = %q, want rotated-out", got)
	}

	other, _, otherSig := signedArtifact(t, "pkg.ptar", []byte("x"))
	want := "unknown key " + other.KeyNum.String()
	if got := v.Signer(otherSig); got != want {
		t.Errorf("Signer(unknown) = %q, want %q", got, want)
	}
}

func TestTrustStoreAddAndKeysAreIsolated(t *testing.T) {
	k1 := &TrustedKey{Name: "one"}
	k2 := &TrustedKey{Name: "two"}

	initial := []*TrustedKey{k1}
	store := NewTrustStore(initial...)
	initial[0] = k2 // must not alter the store

	store.Add(k2)

	keys := store.Keys()
	if len(keys) != 2 || keys[0] != k1 || keys[1] != k2 {
		t.Fatalf("Keys = %v, want [one two]", keys)
	}

	keys[0] = nil
	if store.Keys()[0] != k1 {
		t.Error("mutating the slice returned by Keys altered the store")
	}
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadTrustDir(t *testing.T) {
	dir := t.TempDir()

	pub := string(fixture(t, "other.pub"))
	writeFile(t, filepath.Join(dir, "scoped.pub"), pub)
	writeFile(t, filepath.Join(dir, "scoped.scope"),
		"# registry\n\n  https://example.com/dist/  \nlocal\n")
	writeFile(t, filepath.Join(dir, "unscoped.pub"), string(fixture(t, "plakar-20260815.pub")))
	writeFile(t, filepath.Join(dir, "README"), "not a key")
	if err := os.Mkdir(filepath.Join(dir, "subdir.pub"), 0o755); err != nil {
		t.Fatal(err)
	}

	keys, err := LoadTrustDir(dir)
	if err != nil {
		t.Fatalf("LoadTrustDir: %v", err)
	}
	if len(keys) != 2 {
		t.Fatalf("got %d keys, want 2", len(keys))
	}

	byName := map[string]*TrustedKey{}
	for _, k := range keys {
		byName[k.Name] = k
		if k.Builtin {
			t.Errorf("%s: user keys must not be marked builtin", k.Name)
		}
	}

	scoped := byName["scoped"]
	if scoped == nil {
		t.Fatal("missing key 'scoped'")
	}
	if len(scoped.Scopes) != 2 {
		t.Fatalf("scoped has %d scopes, want 2", len(scoped.Scopes))
	}
	if !scoped.Authorises("https://example.com/dist/pkg/") || !scoped.Authorises(LocalScope) {
		t.Error("scoped key should authorise its registry and local")
	}
	if scoped.Authorises("https://other.example/") {
		t.Error("scoped key authorises an origin outside its scope")
	}

	unscoped := byName["unscoped"]
	if unscoped == nil {
		t.Fatal("missing key 'unscoped'")
	}
	if len(unscoped.Scopes) != 0 || unscoped.Authorises(LocalScope) {
		t.Error("a key without a .scope sidecar must be authorised for nothing")
	}
}

func TestLoadTrustDirMissingIsEmpty(t *testing.T) {
	keys, err := LoadTrustDir(filepath.Join(t.TempDir(), "nope"))
	if err != nil || keys != nil {
		t.Errorf("got %v, %v; want nil, nil", keys, err)
	}
}

func TestLoadTrustDirErrors(t *testing.T) {
	t.Run("not a directory", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "file")
		writeFile(t, f, "")
		if _, err := LoadTrustDir(f); err == nil {
			t.Error("expected an error reading a file as a directory")
		}
	})

	t.Run("bad public key", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "bad.pub"), "garbage")
		_, err := LoadTrustDir(dir)
		if !errors.Is(err, gosignify.ErrInvalidFormat) {
			t.Errorf("got %v, want ErrInvalidFormat", err)
		}
		if err != nil && !strings.Contains(err.Error(), "bad.pub") {
			t.Errorf("error should name the file: %v", err)
		}
	})

	t.Run("bad scope line", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "k.pub"), string(fixture(t, "other.pub")))
		writeFile(t, filepath.Join(dir, "k.scope"), "# c\nhttps://ok.example/\nftp://bad.example/\n")
		_, err := LoadTrustDir(dir)
		if !errors.Is(err, ErrInvalidScope) {
			t.Errorf("got %v, want ErrInvalidScope", err)
		}
		if err != nil && !strings.Contains(err.Error(), "k.scope:3") {
			t.Errorf("error should give file:line, got %v", err)
		}
	})

	t.Run("unreadable scope", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "k.pub"), string(fixture(t, "other.pub")))
		if err := os.Mkdir(filepath.Join(dir, "k.scope"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadTrustDir(dir); err == nil {
			t.Error("expected an error when the scope sidecar cannot be read")
		}
	})
}

func TestLoadTrustStore(t *testing.T) {
	t.Run("builtin only", func(t *testing.T) {
		store, err := LoadTrustStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if got, want := len(store.Keys()), len(BuiltinKeys()); got != want {
			t.Errorf("got %d keys, want the %d builtin keys", got, want)
		}
	})

	t.Run("with user keys", func(t *testing.T) {
		cfg := t.TempDir()
		trust := filepath.Join(cfg, "trust")
		if err := os.Mkdir(trust, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(trust, "mine.pub"), string(fixture(t, "other.pub")))
		writeFile(t, filepath.Join(trust, "mine.scope"), "https://mine.example/\n")

		store, err := LoadTrustStore(cfg)
		if err != nil {
			t.Fatal(err)
		}
		keys := store.Keys()
		if len(keys) != len(BuiltinKeys())+1 {
			t.Fatalf("got %d keys", len(keys))
		}
		last := keys[len(keys)-1]
		if last.Name != "mine" || last.Builtin {
			t.Errorf("user key = %+v", last)
		}
		if got := store.For("https://mine.example/x/"); len(got) != 1 || got[0].Name != "mine" {
			t.Errorf("For(mine) = %v", got)
		}
	})

	t.Run("error propagates", func(t *testing.T) {
		cfg := t.TempDir()
		trust := filepath.Join(cfg, "trust")
		if err := os.Mkdir(trust, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(trust, "bad.pub"), "garbage")
		if store, err := LoadTrustStore(cfg); err == nil {
			t.Errorf("expected error, got store %v", store)
		}
	})
}

func TestScopeStringZeroValue(t *testing.T) {
	if got := (&Scope{}).String(); got != "" {
		t.Errorf("String of an empty scope = %q, want empty", got)
	}
	if (&Scope{}).Matches("https://example.com/") {
		t.Error("an empty scope must match nothing")
	}
}
