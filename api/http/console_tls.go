package httpapi

import (
	"crypto/tls"
	"fmt"
	"os"
)

// consoleTLS 保留未配置证书时的 HTTP 部署方式。启用 HTTPS 后，缺证书或密钥时拒绝降级。
func consoleTLS() (*tls.Config, error) {
	certPath, keyPath := os.Getenv("UPLOADER_TLS_CERT"), os.Getenv("UPLOADER_TLS_KEY")
	if certPath == "" && keyPath == "" {
		return nil, nil
	}
	if certPath == "" || keyPath == "" {
		return nil, fmt.Errorf("启用 HTTPS 需要同时设置 UPLOADER_TLS_CERT 和 UPLOADER_TLS_KEY")
	}
	// 新握手使用续期后的证书，无需重启录制进程。
	load := func(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
		pair, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, fmt.Errorf("加载控制台 HTTPS 证书: %w", err)
		}
		return &pair, nil
	}
	if _, err := load(nil); err != nil {
		return nil, err
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: load}, nil
}
