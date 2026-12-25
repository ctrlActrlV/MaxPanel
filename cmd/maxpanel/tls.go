package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func prepareTLS(dir string, bind net.IP) error {
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	_, certErr := os.Stat(certPath)
	_, keyErr := os.Stat(keyPath)
	if errors.Is(certErr, os.ErrNotExist) && errors.Is(keyErr, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
		if err != nil {
			return err
		}
		cert := &x509.Certificate{
			SerialNumber: serial, Subject: pkix.Name{CommonName: "MaxPanel"},
			NotBefore: time.Now().Add(-5 * time.Minute), NotAfter: time.Now().AddDate(2, 0, 0),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		}
		if !bind.IsUnspecified() && !bind.IsLoopback() {
			cert.IPAddresses = append(cert.IPAddresses, bind)
		}
		if bind.IsUnspecified() {
			addresses, _ := net.InterfaceAddrs()
			for _, addr := range addresses {
				if n, ok := addr.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
					cert.IPAddresses = append(cert.IPAddresses, n.IP)
				}
			}
		}
		raw, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
		if err != nil {
			return err
		}
		keyBytes, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return err
		}
		if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes}), 0600); err != nil {
			return err
		}
		if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw}), 0644); err != nil {
			os.Remove(keyPath)
			return err
		}
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return err
	}
	fmt.Printf("Certificate SHA-256  %X\n", sha256.Sum256(pair.Certificate[0]))
	return nil
}

func healthCheck(host, port, cert string) error {
	raw, err := os.ReadFile(cert)
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(raw) {
		return errors.New("cannot read panel certificate")
	}
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get("https://" + net.JoinHostPort(host, port) + "/api/status")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var status struct {
		Version string `json:"version"`
	}
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&status) != nil || status.Version != Version {
		return errors.New("unexpected panel response or version")
	}
	return nil
}
