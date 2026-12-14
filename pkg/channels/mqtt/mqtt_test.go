package mqtt

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

type testCert struct {
	cert    tls.Certificate
	certPEM []byte
	keyPEM  []byte
	caPEM   []byte
}

func newTestCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "PicoClaw Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create CA certificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse CA certificate: %v", err)
	}
	return cert, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func newSignedCert(
	t *testing.T,
	ca *x509.Certificate,
	caKey *ecdsa.PrivateKey,
	caPEM []byte,
	serial int64,
	dnsNames []string,
	ips []net.IP,
	notBefore, notAfter time.Time,
	opts ...func(*x509.Certificate),
) testCert {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate leaf key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: "test-broker"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}
	for _, opt := range opts {
		opt(tmpl)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create leaf certificate: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal leaf key: %v", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("parse key pair: %v", err)
	}
	return testCert{cert: pair, certPEM: certPEM, keyPEM: keyPEM, caPEM: caPEM}
}

func newTestServerCert(t *testing.T) (testCert, []byte) {
	t.Helper()
	ca, caKey, caPEM := newTestCA(t)
	leaf := newSignedCert(t, ca, caKey, caPEM, 2,
		nil, []net.IP{net.ParseIP("127.0.0.1")},
		time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	return leaf, caPEM
}

func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// startFakeMQTTBroker accepts a single MQTT 3.1.1 client, answers CONNECT with
// CONNACK and SUBSCRIBE with SUBACK, and then keeps the connection open.
func startFakeMQTTBroker(t *testing.T, tlsCfg *tls.Config) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", tlsCfg)
	if err != nil {
		t.Fatalf("tls listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go serveFakeMQTTConn(conn)
		}
	}()
	return ln.Addr().String()
}

func serveFakeMQTTConn(conn net.Conn) {
	defer conn.Close()
	for {
		header, payload, err := readMQTTPacket(conn)
		if err != nil {
			return
		}
		switch header >> 4 {
		case 1: // CONNECT
			_, _ = conn.Write([]byte{0x20, 0x02, 0x00, 0x00})
		case 8: // SUBSCRIBE
			if len(payload) < 2 {
				return
			}
			_, _ = conn.Write([]byte{0x90, 0x03, payload[0], payload[1], 0x00})
		case 12: // PINGREQ
			_, _ = conn.Write([]byte{0xD0, 0x00})
		case 14: // DISCONNECT
			return
		}
	}
}

func readMQTTPacket(r io.Reader) (byte, []byte, error) {
	var header [1]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	multiplier := 1
	remaining := 0
	for {
		var b [1]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, nil, err
		}
		remaining += int(b[0]&0x7f) * multiplier
		if b[0]&0x80 == 0 {
			break
		}
		multiplier *= 128
		if multiplier > 128*128*128 {
			return 0, nil, errors.New("invalid remaining length")
		}
	}
	payload := make([]byte, remaining)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	return header[0], payload, nil
}

func newMQTTTestChannel(t *testing.T, settings *config.MQTTSettings) *MQTTChannel {
	t.Helper()
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	ch, err := NewMQTTChannel(&config.Channel{}, settings, messageBus)
	if err != nil {
		t.Fatalf("NewMQTTChannel: %v", err)
	}
	t.Cleanup(func() { _ = ch.Stop(context.Background()) })
	return ch
}

func TestMQTTTrustedCustomCAConnects(t *testing.T) {
	leaf, caPEM := newTestServerCert(t)
	addr := startFakeMQTTBroker(t, &tls.Config{
		Certificates: []tls.Certificate{leaf.cert},
		MinVersion:   tls.VersionTLS12,
	})
	caFile := writeFile(t, t.TempDir(), "ca.pem", caPEM)
	ch := newMQTTTestChannel(t, &config.MQTTSettings{
		Broker:    "ssl://" + addr,
		AgentID:   "agent",
		TLSCAFile: caFile,
	})
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start with trusted CA: %v", err)
	}
	if !ch.IsRunning() {
		t.Fatal("channel is not running after connect")
	}
}

func TestMQTTRejectsUntrustedCA(t *testing.T) {
	leaf, _ := newTestServerCert(t)
	_, otherCAPEM := newTestServerCert(t)
	addr := startFakeMQTTBroker(t, &tls.Config{
		Certificates: []tls.Certificate{leaf.cert},
		MinVersion:   tls.VersionTLS12,
	})
	caFile := writeFile(t, t.TempDir(), "other-ca.pem", otherCAPEM)
	ch := newMQTTTestChannel(t, &config.MQTTSettings{
		Broker:    "ssl://" + addr,
		AgentID:   "agent",
		TLSCAFile: caFile,
	})
	if err := ch.Start(context.Background()); err == nil {
		t.Fatal("Start succeeded with untrusted CA")
	}
}

func TestMQTTRejectsExpiredCertificate(t *testing.T) {
	ca, caKey, caPEM := newTestCA(t)
	expired := newSignedCert(t, ca, caKey, caPEM, 3,
		nil, []net.IP{net.ParseIP("127.0.0.1")},
		time.Now().Add(-48*time.Hour), time.Now().Add(-time.Hour))
	addr := startFakeMQTTBroker(t, &tls.Config{
		Certificates: []tls.Certificate{expired.cert},
		MinVersion:   tls.VersionTLS12,
	})
	caFile := writeFile(t, t.TempDir(), "ca.pem", caPEM)
	ch := newMQTTTestChannel(t, &config.MQTTSettings{
		Broker:    "ssl://" + addr,
		AgentID:   "agent",
		TLSCAFile: caFile,
	})
	if err := ch.Start(context.Background()); err == nil {
		t.Fatal("Start succeeded with expired server certificate")
	}
}

func TestMQTTRejectsHostnameMismatch(t *testing.T) {
	ca, caKey, caPEM := newTestCA(t)
	wrongName := newSignedCert(t, ca, caKey, caPEM, 4,
		[]string{"broker.example.invalid"}, nil,
		time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	addr := startFakeMQTTBroker(t, &tls.Config{
		Certificates: []tls.Certificate{wrongName.cert},
		MinVersion:   tls.VersionTLS12,
	})
	caFile := writeFile(t, t.TempDir(), "ca.pem", caPEM)
	ch := newMQTTTestChannel(t, &config.MQTTSettings{
		Broker:    "ssl://" + addr,
		AgentID:   "agent",
		TLSCAFile: caFile,
	})
	if err := ch.Start(context.Background()); err == nil {
		t.Fatal("Start succeeded with hostname-mismatched certificate")
	}
}

func TestMQTTClientCertificateFields(t *testing.T) {
	ca, caKey, caPEM := newTestCA(t)
	leaf := newSignedCert(t, ca, caKey, caPEM, 5,
		nil, []net.IP{net.ParseIP("127.0.0.1")},
		time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	clientTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(6),
		Subject:      pkix.Name{CommonName: "picoclaw-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, clientTmpl, ca, &clientKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create client cert: %v", err)
	}
	clientKeyDER, err := x509.MarshalECPrivateKey(clientKey)
	if err != nil {
		t.Fatalf("marshal client key: %v", err)
	}
	dir := t.TempDir()
	caFile := writeFile(t, dir, "ca.pem", caPEM)
	certFile := writeFile(t, dir, "client.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyFile := writeFile(t, dir, "client.key", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: clientKeyDER}))

	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(caPEM) {
		t.Fatal("append client CA")
	}
	addr := startFakeMQTTBroker(t, &tls.Config{
		Certificates: []tls.Certificate{leaf.cert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    clientCAs,
		MinVersion:   tls.VersionTLS12,
	})
	ch := newMQTTTestChannel(t, &config.MQTTSettings{
		Broker:            "ssl://" + addr,
		AgentID:           "agent",
		TLSCAFile:         caFile,
		TLSClientCertFile: certFile,
		TLSClientKeyFile:  keyFile,
	})
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start with client certificate: %v", err)
	}
}

func TestMQTTTLSConfigValidation(t *testing.T) {
	cfg := &config.MQTTSettings{Broker: "tcp://127.0.0.1:1883"}
	tlsCfg, err := tlsConfigForBroker(cfg)
	if err != nil {
		t.Fatalf("tcp tlsConfigForBroker: %v", err)
	}
	if tlsCfg != nil {
		t.Fatal("plain tcp broker should not enable TLS")
	}

	cfg = &config.MQTTSettings{Broker: "ssl://broker.example:8883"}
	tlsCfg, err = tlsConfigForBroker(cfg)
	if err != nil {
		t.Fatalf("ssl tlsConfigForBroker: %v", err)
	}
	if tlsCfg == nil {
		t.Fatal("ssl broker should enable TLS")
	}
	if tlsCfg.InsecureSkipVerify || tlsCfg.ServerName != "broker.example" {
		t.Fatalf("unexpected TLS config: %+v", tlsCfg)
	}

	bad := &config.MQTTSettings{Broker: "ssl://broker.example:8883", TLSCAFile: filepath.Join(t.TempDir(), "missing.pem")}
	if _, err := tlsConfigForBroker(bad); err == nil {
		t.Fatal("missing CA file should return an error")
	}
	bad = &config.MQTTSettings{
		Broker:            "ssl://broker.example:8883",
		TLSClientCertFile: "/tmp/cert.pem",
	}
	if _, err := tlsConfigForBroker(bad); err == nil {
		t.Fatal("client certificate without key should return an error")
	}
}
