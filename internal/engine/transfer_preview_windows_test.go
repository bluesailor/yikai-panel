//go:build windows

package engine

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransferPassword(t *testing.T) {
	for _, test := range []struct {
		password string
		valid    bool
	}{
		{"", true},
		{"Aa5@!#$z", true},
		{"Aa12345", false},
		{"aaaa1234", false},
		{"AAAA1234", false},
	} {
		if err := ValidateTransferPassword(test.password); (err == nil) != test.valid {
			t.Errorf("unexpected validation result for a %d-character fixture", len(test.password))
		}
	}
	password, err := GenerateTransferPassword()
	if err != nil {
		t.Fatal(err)
	}
	if len(password) != 16 || ValidateTransferPassword(password) != nil ||
		!strings.ContainsAny(password, "0123456789") || !strings.ContainsAny(password, "@!#$") {
		t.Fatal("generated password did not meet the expected rules")
	}
}

func TestLegacyTransferOptionsKeepPlainFTPDisabled(t *testing.T) {
	r := testRuntime(t)
	if err := os.MkdirAll(r.transferDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.transferDir("panel-options.json"), []byte(`{"SFTPPort":2022,"FTPSPort":2121,"LAN":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	options, err := r.TransferOptions()
	if err != nil || options.FTP || options.FTPPort != 21 || options.FTPSPort != 2121 || !options.LAN {
		t.Fatalf("unexpected transfer options after upgrade: %+v, %v", options, err)
	}
}

func TestTransferPreview(t *testing.T) {
	exe := os.Getenv("YIKAI_TRANSFER_TEST_EXE")
	if exe == "" {
		t.Skip("set YIKAI_TRANSFER_TEST_EXE to the official Windows SFTPGo executable")
	}
	ctx := context.Background()
	r := testRuntime(t)
	defer func() {
		if err := r.StopTransfer(ctx); err != nil {
			t.Error(err)
		}
		if t.Failed() {
			b, _ := os.ReadFile(r.Path("logs", "go-sftpgo.log"))
			t.Log(string(b))
			b, _ = os.ReadFile(r.Path("logs", "file-transfer.log"))
			t.Log(string(b))
		}
	}()
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(r.TransferComponent()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.TransferComponent(), b, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(filepath.Dir(r.TransferComponent()), "templates"), os.DirFS(filepath.Join(filepath.Dir(exe), "templates"))); err != nil {
		t.Fatal(err)
	}
	site, err := r.Create(ctx, CreateOptions{Name: "transfer-preview", Database: "none"})
	if err != nil {
		t.Fatal(err)
	}
	peer, err := r.Create(ctx, CreateOptions{Name: "separate-preview", Database: "none"})
	if err != nil {
		t.Fatal(err)
	}
	var listeners []net.Listener
	free := func() int {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		listeners = append(listeners, l)
		return l.Addr().(*net.TCPAddr).Port
	}
	o := TransferOptions{SFTPPort: free(), FTPPort: free(), FTPSPort: free(), AdminPort: free(), PassiveStart: free(), FTPS: true}
	o.PassiveEnd = o.PassiveStart
	for _, l := range listeners {
		l.Close()
	}
	o.Certificate, o.Key = r.Path("transfer.crt"), r.Path("transfer.key")
	python := func(script string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "python", append([]string{"-c", script}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	python(`
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from datetime import datetime, timezone, timedelta
from ipaddress import ip_address
import sys
k = rsa.generate_private_key(public_exponent=65537, key_size=2048)
n = x509.Name([x509.NameAttribute(x509.NameOID.COMMON_NAME, "127.0.0.1")])
now = datetime.now(timezone.utc)
c = x509.CertificateBuilder().subject_name(n).issuer_name(n).public_key(k.public_key()).serial_number(x509.random_serial_number()).not_valid_before(now-timedelta(minutes=1)).not_valid_after(now+timedelta(days=1)).add_extension(x509.SubjectAlternativeName([x509.IPAddress(ip_address("127.0.0.1"))]), False).sign(k, hashes.SHA256())
with open(sys.argv[1], "wb") as f:
    f.write(c.public_bytes(serialization.Encoding.PEM))
with open(sys.argv[2], "wb") as f:
    f.write(k.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.TraditionalOpenSSL, serialization.NoEncryption()))
`, o.Certificate, o.Key)
	if err := r.StartTransfer(ctx, o); err != nil {
		t.Fatal(err)
	}
	if r.ServiceListening(TransferService, o.FTPPort) {
		t.Fatal("plain FTP started without being enabled")
	}
	account := TransferAccount{Username: "preview", Password: "Aa5@!#$z", Status: 1}
	if err := r.SaveTransferAccount(ctx, site.ID, account, false, false); err != nil {
		t.Fatal(err)
	}
	if err := r.CheckNewTransferUsername(ctx, "Preview"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected the existing username to be detected case-insensitively; got %v", err)
	}
	generated, err := GenerateTransferUsername(site.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.CheckNewTransferUsername(ctx, generated); err != nil {
		t.Fatal(err)
	}
	home := r.TransferProjectDirectory(site)
	if err := os.WriteFile(filepath.Join(home, "sample.txt"), []byte("transfer preview"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(mode string) {
		t.Helper()
		python(`
import ftplib, io, os, socket, ssl, sys, paramiko
sp, fp, cert, username = sys.argv[1:5]
password = sys.argv[5]
mode = sys.argv[6]
def deny(call, exceptions):
    try:
        call()
    except exceptions:
        return
    raise AssertionError("operation unexpectedly succeeded")
plain = ftplib.FTP()
plain.connect("127.0.0.1", int(fp), timeout=5)
source = "https://github.com/drakkan/sftpgo/tree/v"
assert source in plain.getwelcome()
deny(lambda: plain.login(username, password), (ftplib.error_perm, ftplib.error_temp))
plain.close()
t = paramiko.Transport(socket.create_connection(("127.0.0.1", int(sp)), 5))
f = ftplib.FTP_TLS(context=ssl.create_default_context(cafile=cert))
f.connect("127.0.0.1", int(fp), timeout=5)
if mode == "disabled":
    t.start_client(timeout=5)
    deny(lambda: t.auth_password(username, password), paramiko.AuthenticationException)
    deny(lambda: f.login(username, password), ftplib.error_perm)
    t.close()
    f.close()
    sys.exit()
t.connect(username=username, password=password)
assert source.encode() in t.get_banner()
s = paramiko.SFTPClient.from_transport(t)
f.login(username, password)
f.prot_p()
assert s.open("sample.txt").read() == b"transfer preview"
assert "sample.txt" in f.nlst()
assert "index.php" not in s.listdir()
assert "index.php" not in f.nlst()
deny(lambda: t.open_session().exec_command("dir"), (paramiko.SSHException, EOFError))
if mode == "read":
    deny(lambda: s.open("upload.txt", "w"), OSError)
    deny(lambda: f.storbinary("STOR upload.txt", io.BytesIO(b"forbidden")), ftplib.error_perm)
else:
    with s.open("sftp.txt", "w") as target:
        target.write("sftp data")
    f.storbinary("STOR ftps.txt", io.BytesIO(b"ftps data"))
    output = io.BytesIO()
    f.retrbinary("RETR sftp.txt", output.write)
    assert output.getvalue() == b"sftp data"
    assert s.open("ftps.txt").read() == b"ftps data"
s.close()
t.close()
f.quit()
`, fmt.Sprint(o.SFTPPort), fmt.Sprint(o.FTPSPort), o.Certificate, account.Username, account.Password, mode)
	}
	check("read")
	accountUpdate := account
	accountUpdate.Password = ""
	if err := r.SaveTransferAccount(ctx, site.ID, accountUpdate, true, true); err != nil {
		t.Fatal(err)
	}
	check("write")
	if err := r.Service(ctx, TransferService, "stop"); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "peer")
	junction := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"New-Item -ItemType Junction -Path $env:YIKAI_TEST_LINK -Target $env:YIKAI_TEST_PEER -ErrorAction Stop | Out-Null")
	junction.Env = append(os.Environ(), "YIKAI_TEST_LINK="+link, "YIKAI_TEST_PEER="+peer.Directory)
	if out, err := junction.CombinedOutput(); err != nil {
		t.Fatalf("create transfer directory junction: %v\n%s", err, out)
	}
	if err := r.StartTransfer(ctx, o); err == nil {
		t.Fatal("started with a junction in the transfer data directory")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := r.Service(ctx, TransferService, "start"); err != nil {
		t.Fatal(err)
	}
	if err := r.Service(ctx, TransferService, "stop"); err != nil {
		t.Fatal(err)
	}
	o.FTP = true
	if err := r.StartTransfer(ctx, o); err != nil {
		t.Fatal(err)
	}
	if err := r.Service(ctx, TransferService, "restart"); err != nil {
		t.Fatal(err)
	}
	if !r.TransferListening(o) {
		t.Fatal("not all configured listeners restarted")
	}
	python(`
import ftplib, io, sys
with ftplib.FTP() as ftp:
    ftp.connect("127.0.0.1", int(sys.argv[1]), timeout=5)
    ftp.login(sys.argv[2], sys.argv[3])
    ftp.storbinary("STOR plain.txt", io.BytesIO(b"plain FTP data"))
    target = io.BytesIO()
    ftp.retrbinary("RETR plain.txt", target.write)
    assert target.getvalue() == b"plain FTP data"
`, fmt.Sprint(o.FTPPort), account.Username, account.Password)
	check("write")
	accounts, err := r.TransferAccounts(ctx)
	if err != nil || len(accounts) != 1 || accounts[0].Username != account.Username {
		t.Fatalf("account not persisted: %v", err)
	}
	accountUpdate.Status = 0
	if err := r.SaveTransferAccount(ctx, site.ID, accountUpdate, true, true); err != nil {
		t.Fatal(err)
	}
	check("disabled")

	if panel := os.Getenv("YIKAI_TRANSFER_TEST_PANEL"); panel != "" {
		body, err := os.ReadFile(panel)
		if err != nil {
			t.Fatal(err)
		}
		path := r.Path("soft", "panel", "YikaiPanel-Go.exe")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0700); err != nil {
			t.Fatal(err)
		}
		selectedAccount := TransferAccount{Username: account.Username, Status: 1, Home: site.Directory}
		if err := r.SaveTransferAccount(ctx, site.ID, selectedAccount, true, true); err != nil {
			t.Fatal(err)
		}
		accounts, err := r.TransferAccounts(ctx)
		if err != nil || len(accounts) != 1 || !strings.EqualFold(accounts[0].Home, site.Directory) || accounts[0].Project != site.ID {
			t.Fatalf("project upload directory did not round trip: %v", err)
		}
		if err := r.Service(ctx, TransferService, "restart"); err != nil {
			t.Fatal(err)
		}
		checkSelected := func(name string) {
			t.Helper()
			python(`
import ftplib, io, socket, ssl, sys, paramiko
fp, tp, sp, cert, name = sys.argv[1:6]
username, password = 'preview', 'Aa5@!#$z'
with ftplib.FTP() as ftp:
    ftp.connect('127.0.0.1', int(fp), timeout=5)
    ftp.login(username, password)
    ftp.storbinary('STOR ' + name, io.BytesIO(b'project upload'))
with ftplib.FTP_TLS(context=ssl.create_default_context(cafile=cert)) as ftp:
    ftp.connect('127.0.0.1', int(tp), timeout=5)
    ftp.login(username, password)
    ftp.prot_p()
    body = io.BytesIO()
    ftp.retrbinary('RETR ' + name, body.write)
    assert body.getvalue() == b'project upload'
with paramiko.Transport(socket.create_connection(('127.0.0.1', int(sp)), 5)) as connection:
    connection.connect(username=username, password=password)
    with paramiko.SFTPClient.from_transport(connection) as sftp:
        assert name in sftp.listdir()
        assert sftp.open(name).read() == b'project upload'
`, fmt.Sprint(o.FTPPort), fmt.Sprint(o.FTPSPort), fmt.Sprint(o.SFTPPort), o.Certificate, name)
		}
		checkSelected("project.txt")
		custom := r.Path("uploads")
		if err := os.MkdirAll(custom, 0700); err != nil {
			t.Fatal(err)
		}
		selectedAccount.Home = custom
		if err := r.SaveTransferAccount(ctx, site.ID, selectedAccount, true, true); err != nil {
			t.Fatal(err)
		}
		checkSelected("custom.txt")
		for _, file := range []string{filepath.Join(site.Directory, "project.txt"), filepath.Join(custom, "custom.txt"), filepath.Join(home, "plain.txt")} {
			if _, err := os.Stat(file); err != nil {
				t.Fatalf("expected retained file %s: %v", file, err)
			}
		}
		selectedAccount.Home = ""
		if err := r.SaveTransferAccount(ctx, site.ID, selectedAccount, true, true); err != nil {
			t.Fatal(err)
		}
		check("write")
	}
}
