// Copyright (C) 2019-2026 vdaas.org vald team <vald@vdaas.org>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// You may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package tls

import (
	"crypto/tls"
	"testing"

	"github.com/vdaas/vald/internal/errors"
	testdata "github.com/vdaas/vald/internal/test"
)

func TestCurvePreferencesDefaults(t *testing.T) {
	certPath := testdata.GetTestdataPath("tls/server.crt")
	keyPath := testdata.GetTestdataPath("tls/server.key")
	caPath := testdata.GetTestdataPath("tls/ca.pem")

	tests := []struct {
		name   string
		newCfg func(...Option) (*Config, error)
		opts   []Option
		curves []tls.CurveID
	}{
		{
			name:   "server config leaves CurvePreferences nil so crypto/tls defaults apply",
			newCfg: NewServerConfig,
			opts:   []Option{WithCert(certPath), WithKey(keyPath)},
			curves: nil,
		},
		{
			name:   "client config leaves CurvePreferences nil so crypto/tls defaults apply",
			newCfg: NewClientConfig,
			opts:   []Option{WithCa(caPath)},
			curves: nil,
		},
		{
			name:   "explicit server CurvePreferences are preserved",
			newCfg: NewServerConfig,
			opts: []Option{
				WithCert(certPath),
				WithKey(keyPath),
				WithTLSConfig(&tls.Config{
					CurvePreferences: []tls.CurveID{tls.CurveP256},
				}),
			},
			curves: []tls.CurveID{tls.CurveP256},
		},
		{
			name:   "explicit client CurvePreferences are preserved",
			newCfg: NewClientConfig,
			opts: []Option{
				WithCa(caPath),
				WithTLSConfig(&tls.Config{
					CurvePreferences: []tls.CurveID{tls.X25519},
				}),
			},
			curves: []tls.CurveID{tls.X25519},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := tt.newCfg(tt.opts...)
			if err != nil {
				t.Fatalf("NewConfig: %v", err)
			}
			if len(cfg.CurvePreferences) != len(tt.curves) {
				t.Fatalf("CurvePreferences = %v, want %v", cfg.CurvePreferences, tt.curves)
			}
			for i, c := range tt.curves {
				if cfg.CurvePreferences[i] != c {
					t.Fatalf("CurvePreferences = %v, want %v", cfg.CurvePreferences, tt.curves)
				}
			}
		})
	}
}

func TestHandshakeNegotiatesHybridPostQuantumGroup(t *testing.T) {
	certPath := testdata.GetTestdataPath("tls/server.crt")
	keyPath := testdata.GetTestdataPath("tls/server.key")
	caPath := testdata.GetTestdataPath("tls/ca.pem")

	serverCfg, err := NewServerConfig(WithCert(certPath), WithKey(keyPath))
	if err != nil {
		t.Fatalf("server config: %v", err)
	}

	tests := []struct {
		name string
		opts []Option
		want tls.CurveID
	}{
		{
			name: "default client negotiates the hybrid post-quantum group",
			opts: []Option{WithCa(caPath)},
			want: tls.X25519MLKEM768,
		},
		{
			name: "P-256 only client still connects",
			opts: []Option{
				WithCa(caPath),
				WithTLSConfig(&tls.Config{
					CurvePreferences: []tls.CurveID{tls.CurveP256},
				}),
			},
			want: tls.CurveP256,
		},
		{
			name: "X25519 only client still connects",
			opts: []Option{
				WithCa(caPath),
				WithTLSConfig(&tls.Config{
					CurvePreferences: []tls.CurveID{tls.X25519},
				}),
			},
			want: tls.X25519,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clientCfg, err := NewClientConfig(tt.opts...)
			if err != nil {
				t.Fatalf("client config: %v", err)
			}
			got, err := handshakeCurve(serverCfg, clientCfg)
			if err != nil {
				t.Fatalf("handshake: %v", err)
			}
			if got != tt.want {
				t.Fatalf("negotiated curve = %d, want %d", got, tt.want)
			}
		})
	}
}

// handshakeCurve runs one TLS handshake over loopback and returns the group
// negotiated by the client.
func handshakeCurve(serverCfg, clientCfg *Config) (tls.CurveID, error) {
	ln, err := tls.Listen("tcp", "127.0.0.1:0", serverCfg)
	if err != nil {
		return 0, err
	}
	defer ln.Close()

	errCh := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		sconn, ok := conn.(*tls.Conn)
		if !ok {
			conn.Close()
			errCh <- errors.Errorf("accepted connection is %T, want *tls.Conn", conn)
			return
		}
		err = sconn.Handshake()
		sconn.Close()
		errCh <- err
	}()

	conn, err := tls.Dial("tcp", ln.Addr().String(), clientCfg)
	if err != nil {
		return 0, err
	}
	curve := conn.ConnectionState().CurveID
	conn.Close()
	if err := <-errCh; err != nil {
		return 0, err
	}
	return curve, nil
}
