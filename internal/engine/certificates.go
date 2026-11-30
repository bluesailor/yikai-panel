package engine

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"time"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func (r *Runtime) CertificatePaths(s *settings.Site) (string, string) {
	kind := "sites"
	if s.CertificateSource == "custom" {
		kind = "custom"
	}
	return r.Path("config", "ssl", kind, s.ID+".crt"), r.Path("config", "ssl", kind, s.ID+".key")
}
func serial() *big.Int { n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128)); return n }
func (r *Runtime) localCA() (*x509.Certificate, crypto.Signer, error) {
	cert := r.Path("config", "ssl", "ca", "yikai-local-root.crt")
	key := r.Path("config", "ssl", "ca", "yikai-local-root.key")
	if settings.Exists(cert) || settings.Exists(key) {
		pair, err := tls.LoadX509KeyPair(cert, key)
		if err != nil {
			return nil, nil, fmt.Errorf("existing CA cannot be loaded; preserved: %w", err)
		}
		ca, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return nil, nil, err
		}
		if time.Until(ca.NotAfter) < 30*24*time.Hour {
			return nil, nil, errors.New("local root certificate expires soon; explicit renewal required")
		}
		signer, ok := pair.PrivateKey.(crypto.Signer)
		if !ok {
			return nil, nil, errors.New("invalid CA key")
		}
		return ca, signer, nil
	}
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, err
	}
	host, _ := os.Hostname()
	template := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "Yikai Panel Local Root (" + host + ")", Organization: []string{"Yikai Panel"}}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(10, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		return nil, nil, err
	}
	if err = settings.AtomicWrite(key, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)}), 0600); err != nil {
		return nil, nil, err
	}
	if err = settings.AtomicWrite(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		return nil, nil, err
	}
	ca, err := x509.ParseCertificate(der)
	return ca, private, err
}
func (r *Runtime) ConfigureHTTPS(ctx context.Context, s *settings.Site, on bool, source, certPath, keyPath string, renew bool) (resultErr error) {
	old := *s
	originals := map[string][]byte{}
	committed, configSaved := false, false
	defer func() {
		if committed {
			return
		}
		for path, b := range originals {
			var err error
			if b == nil {
				err = os.Remove(path)
				if os.IsNotExist(err) {
					err = nil
				}
			} else {
				err = settings.AtomicWrite(path, b, 0600)
			}
			resultErr = errors.Join(resultErr, err)
		}
		*s = old
		if configSaved {
			resultErr = errors.Join(resultErr, r.Settings.Save())
			if r.Alive(r.Settings.WebServer) {
				resultErr = errors.Join(resultErr, r.Reload(context.Background()))
			}
		}
	}()
	if on {
		if !settings.OneOf(source, "auto", "custom") {
			return errors.New("invalid certificate source")
		}
		s.CertificateSource = source
		cert, key := r.CertificatePaths(s)
		var certBytes, keyBytes []byte
		if source == "custom" {
			var err error
			certBytes, err = os.ReadFile(certPath)
			if err != nil {
				*s = old
				return err
			}
			keyBytes, err = os.ReadFile(keyPath)
			if err != nil {
				*s = old
				return err
			}
		} else if renew || !settings.Exists(cert) || !settings.Exists(key) {
			ca, signer, err := r.localCA()
			if err != nil {
				*s = old
				return err
			}
			private, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				*s = old
				return err
			}
			template := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: s.Domain}, DNSNames: []string{s.Domain, "localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(2, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
			der, err := x509.CreateCertificate(rand.Reader, template, ca, &private.PublicKey, signer)
			if err != nil {
				*s = old
				return err
			}
			certBytes = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
			keyBytes = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)})
		} else {
			certBytes, _ = os.ReadFile(cert)
			keyBytes, _ = os.ReadFile(key)
		}
		pair, err := tls.X509KeyPair(certBytes, keyBytes)
		if err != nil {
			*s = old
			return err
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			*s = old
			return err
		}
		if err = leaf.VerifyHostname(s.Domain); err != nil {
			*s = old
			return err
		}
		if time.Now().Before(leaf.NotBefore) || time.Now().After(leaf.NotAfter) {
			*s = old
			return errors.New("certificate is not currently valid")
		}
		for _, p := range []string{cert, key} {
			prior, readErr := os.ReadFile(p)
			if readErr != nil && !os.IsNotExist(readErr) {
				return readErr
			}
			originals[p] = prior
			if err = settings.Backup(p, r.Settings.Root); err != nil {
				*s = old
				return err
			}
		}
		if err = settings.AtomicWrite(key, keyBytes, 0600); err == nil {
			err = settings.AtomicWrite(cert, certBytes, 0600)
		}
		if err != nil {
			*s = old
			return err
		}
		if s.HTTPSPort == 0 {
			used := map[int]bool{r.Settings.DBManagerPort: true, r.Settings.DBFastCGIPort: true, r.Settings.MySQL57Port: true, r.Settings.MySQL80Port: true}
			for _, v := range r.Settings.Sites {
				used[v.HTTPPort] = true
				used[v.HTTPSPort] = true
			}
			p, err := freePort(8443, used)
			if err != nil {
				*s = old
				return err
			}
			s.HTTPSPort = p
		}
	}
	s.HTTPS = on
	if err := r.Settings.Save(); err != nil {
		*s = old
		return err
	}
	configSaved = true
	if r.Alive(r.Settings.WebServer) {
		if err := r.Reload(ctx); err != nil {
			return err
		}
	}
	committed = true
	return nil
}
func (r *Runtime) TrustCA(ctx context.Context) error {
	if _, _, err := r.localCA(); err != nil {
		return err
	}
	_, err := Run(ctx, "certutil.exe", "", "-user", "-addstore", "Root", r.Path("config", "ssl", "ca", "yikai-local-root.crt"))
	return err
}
