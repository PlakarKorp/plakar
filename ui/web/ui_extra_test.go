package web

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestUiReturnsListenError(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)

	// Occupy the port so ListenAndServe fails immediately.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()

	errCh := make(chan error, 1)
	go func() {
		errCh <- Ui(repo, ctx, l.Addr().String(), &UiOptions{NoSpawn: true, NoRefresh: true})
	}()

	select {
	case err := <-errCh:
		require.Error(t, err, "Ui must surface the listen error")
		require.NotErrorIs(t, err, http.ErrServerClosed)
	case <-time.After(5 * time.Second):
		ctx.GetInner().Cancel(nil)
		t.Fatal("Ui did not return although the address is in use")
	}
}

func TestUiLaunchCodeRejectsWrongCode(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)

	addr := freePort(t)
	errCh := make(chan error, 1)
	go func() {
		errCh <- Ui(repo, ctx, addr, &UiOptions{NoSpawn: true, NoRefresh: true, Token: "secret-token"})
	}()
	t.Cleanup(func() {
		ctx.GetInner().Cancel(nil)
		<-errCh
	})

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	var resp *http.Response
	require.Eventually(t, func() bool {
		var err error
		resp, err = client.Get("http://" + addr + "/?plakar_launch=not-the-code")
		return err == nil
	}, 3*time.Second, 25*time.Millisecond, "server never became reachable")
	defer resp.Body.Close()

	// A guessed launch code must never be redeemed for the token.
	require.NotEqual(t, http.StatusFound, resp.StatusCode)
	require.NotContains(t, resp.Header.Get("Location"), "secret-token")

	// Without any launch code the root serves the UI, not a redirect.
	resp2, err := client.Get("http://" + addr + "/")
	require.NoError(t, err)
	resp2.Body.Close()
	require.NotEqual(t, http.StatusFound, resp2.StatusCode)
}

func writeSelfSignedCert(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	kder, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)

	dir := t.TempDir()
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}), 0o600))
	return certFile, keyFile
}

func TestUiServesHTTPSWithCertAndKey(t *testing.T) {
	stdout := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, stdout, bytes.NewBuffer(nil), nil)
	certFile, keyFile := writeSelfSignedCert(t)

	addr := freePort(t)
	errCh := make(chan error, 1)
	go func() {
		errCh <- Ui(repo, ctx, addr, &UiOptions{NoSpawn: true, NoRefresh: true, Cert: certFile, Key: keyFile})
	}()

	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
	var status int
	require.Eventually(t, func() bool {
		resp, err := client.Get("https://" + addr + "/api/info")
		if err != nil {
			return false
		}
		resp.Body.Close()
		status = resp.StatusCode
		return true
	}, 3*time.Second, 25*time.Millisecond, "TLS server never became reachable")
	require.Equal(t, http.StatusOK, status)

	// Plain HTTP must not be served on a TLS listener.
	if resp, err := http.Get("http://" + addr + "/api/info"); err == nil {
		resp.Body.Close()
		require.NotEqual(t, http.StatusOK, resp.StatusCode)
	}

	ctx.GetInner().Cancel(nil)
	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Ui did not return after cancellation")
	}
	require.True(t, strings.Contains(stdout.String(), "launching webUI at https://"+addr),
		"stdout should announce the https URL, got %q", stdout.String())
}
