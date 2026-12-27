package httpapi

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestConsoleTLS(t *testing.T) {
	t.Setenv("UPLOADER_TLS_CERT", "")
	t.Setenv("UPLOADER_TLS_KEY", "")
	if cfg, err := consoleTLS(); err != nil || cfg != nil {
		t.Fatal("未配置证书应保持 HTTP")
	}
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	t.Setenv("UPLOADER_TLS_CERT", certPath)
	if _, err := consoleTLS(); err == nil {
		t.Fatal("证书配置不完整时禁止降级到 HTTP")
	}
	t.Setenv("UPLOADER_TLS_KEY", keyPath)
	if _, err := consoleTLS(); err == nil {
		t.Fatal("证书文件缺失时应返回错误")
	}

	// 借用标准库测试服务的证书，仓库不保存密钥材料。
	src := httptest.NewTLSServer(http.NotFoundHandler())
	defer src.Close()
	pair := src.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, name string, content []byte) {
		t.Helper()
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: name, Bytes: content}), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(certPath, "CERTIFICATE", pair.Certificate[0])
	write(keyPath, "PRIVATE KEY", key)
	cfg, err := consoleTLS()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MinVersion < tls.VersionTLS12 {
		t.Fatal("TLS 最低版本设置错误")
	}
	if _, err := cfg.GetCertificate(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(certPath); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.GetCertificate(nil); err == nil {
		t.Fatal("新握手没有重新读取证书")
	}
	write(certPath, "CERTIFICATE", pair.Certificate[0])
	if _, err := cfg.GetCertificate(nil); err != nil {
		t.Fatal(err)
	}
}
