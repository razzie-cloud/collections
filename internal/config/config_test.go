package config

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validEnv() map[string]string {
	return map[string]string{"ORIGIN": "http://collections.localhost:8080", "ACCESS_GATEWAY_URL": "http://access-gateway:8080", "POSTGRES_URI": "postgres://collections:password@localhost/collections"}
}

func TestLoadOriginsAndFlags(t *testing.T) {
	values := validEnv()
	c, err := Load([]string{"--port", "9090", "--log-level", "debug"}, func(k string) string { return values[k] })
	if err != nil || c.Port != "9090" || c.LogLevel != "DEBUG" || c.Address() != ":9090" {
		t.Fatalf("flag precedence: %+v, %v", c, err)
	}
	for _, tc := range []struct{ key, value string }{
		{"ORIGIN", "http://collections.localhost/"}, {"ORIGIN", "http://user:pass@collections.localhost"},
		{"ORIGIN", "http://collections.localhost?"}, {"ORIGIN", "http://collections.localhost:70000"},
		{"ORIGIN", "http://collections.localhost#"},
		{"ORIGIN", "http://collections.localhost:"},
		{"ACCESS_GATEWAY_URL", ""}, {"SERVICE_PORT", "0"}, {"LOG_LEVEL", "trace"},
	} {
		t.Run(tc.key+tc.value, func(t *testing.T) {
			env := validEnv()
			env[tc.key] = tc.value
			if _, err := Load(nil, func(k string) string { return env[k] }); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}

func TestDirectURIWinsAndPasswordFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(path, []byte("secret@with:reserved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c := Config{PostgresURI: "postgres://collections:old@localhost/collections", PostgresURIFrom: "invalid", BrokerTokenFile: "does-not-exist", PasswordFile: path}
	got, err := c.DatabaseURI(t.Context())
	if err != nil || !strings.Contains(got, "secret%40with%3Areserved@") {
		t.Fatalf("direct database config: %q %v", got, err)
	}
}

func TestAuthenticatedDiscovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	token := "v1.collections.1." + strings.Repeat("A", 43)
	if err := os.WriteFile(path, []byte(token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("client") != "collections" || r.URL.Query().Get("token") != token {
			t.Error("missing scoped token")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte("postgres://collections:fixture@localhost/collections"))
	}))
	defer server.Close()
	c := Config{PostgresURIFrom: server.URL + "/v1/instances/postgres/collections/uri?client=collections", BrokerTokenFile: path}
	got, err := c.DatabaseURI(t.Context())
	if err != nil || got != "postgres://collections:fixture@localhost/collections" {
		t.Fatalf("discovery: %q %v", got, err)
	}
}

func TestIngestionConfig(t *testing.T) {
	for _, tc := range []struct {
		port, clients string
		valid         bool
	}{
		{"", "", true}, {"8082", `{}`, true}, {"8082", `{"watchtower":"https://watchtower.example"}`, true},
		{"8082", "", false}, {"", `{}`, false}, {"8080", `{}`, false}, {"0", `{}`, false}, {"65536", `{}`, false},
		{"8082", `{"watchtower":"https://watchtower.example","watchtower":"https://other.example"}`, false},
		{"8082", `{"watchtower":"https://watchtower.example/"}`, false}, {"8082", `{"watchtower":"https://*.example"}`, false},
		{"8082", `{"watchtower":"https://user:pass@watchtower.example"}`, false}, {"8082", `{"other":"https://other.example"}`, false},
	} {
		values := validEnv()
		values["INGEST_PORT"] = tc.port
		values["INGEST_CLIENTS"] = tc.clients
		c, e := Load(nil, func(k string) string { return values[k] })
		if (e == nil) != tc.valid {
			t.Fatalf("valid=%t got config=%t err=%v", tc.valid, c.IngestPort != "", e)
		}
	}
}

func TestCapacityLimits(t *testing.T) {
	for _, tc := range []struct {
		name              string
		env               map[string]string
		args              []string
		rows, collections int
		bytes             int64
	}{
		{"defaults", nil, nil, 10000, 128, 104857600},
		{"empty", map[string]string{"MAX_ROWS": "", "MAX_COLLECTIONS": "", "MAX_OWNER_BYTES": ""}, nil, 10000, 128, 104857600},
		{"environment", map[string]string{"MAX_ROWS": "20000", "MAX_COLLECTIONS": "256", "MAX_OWNER_BYTES": "5368709120"}, nil, 20000, 256, 5368709120},
		{"flags", map[string]string{"MAX_ROWS": "20000", "MAX_COLLECTIONS": "256", "MAX_OWNER_BYTES": "5368709120"}, []string{"--max-rows=2", "--max-collections=3", "--max-owner-bytes=1024"}, 2, 3, 1024},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnv()
			for k, v := range tc.env {
				env[k] = v
			}
			c, err := Load(tc.args, func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			if c.MaxRows != tc.rows || c.MaxCollections != tc.collections || c.MaxOwnerBytes != tc.bytes {
				t.Fatalf("unexpected limits: %+v", c)
			}
		})
	}
	for _, key := range []string{"MAX_ROWS", "MAX_COLLECTIONS", "MAX_OWNER_BYTES"} {
		for _, value := range []string{"0", "-1", "1.5", "abc", "9223372036854775808"} {
			t.Run(key+"/"+value, func(t *testing.T) {
				env := validEnv()
				env[key] = value
				if _, err := Load(nil, func(k string) string { return env[k] }); err == nil || !strings.Contains(err.Error(), key) {
					t.Fatalf("expected %s validation error, got %v", key, err)
				}
			})
		}
	}
	env := validEnv()
	env["MAX_ROWS"] = "2147483648"
	if _, err := Load(nil, func(k string) string { return env[k] }); err == nil {
		t.Fatal("row count exceeds PostgreSQL integer range")
	}
}

func TestMaxJoins(t *testing.T) {
	for _, v := range []string{"", "0", "5", "12", "13", "-1", "bad"} {
		env := validEnv()
		env["MAX_JOINS"] = v
		c, e := Load(nil, func(k string) string { return env[k] })
		if (e != nil) != (v == "13" || v == "-1" || v == "bad") || v == "" && c.MaxJoins != 3 || v == "5" && c.MaxJoins != 5 || v == "0" && c.MaxJoins != 0 {
			t.Fatal(v, c.MaxJoins, e)
		}
	}
}
