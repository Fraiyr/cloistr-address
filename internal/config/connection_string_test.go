package config

import (
	"testing"

	"github.com/lib/pq"
)

// Every value reaches the driver exactly as given: a space in one must not end
// it, and make what follows a setting of its own.
func TestConnectionString_ValuesStayValues(t *testing.T) {
	for _, v := range []string{"plain", "two words", "x sslmode=disable host=evil.example", `it's`, `back\slash`, `end\`, `\' host=evil.example`} {
		c := DatabaseConfig{Host: "db.example", Port: 5433, User: "u " + v, Password: v, Database: "d " + v, SSLMode: "require"}
		got, err := pq.NewConfig(c.ConnectionString())
		if err != nil {
			t.Errorf("%q: %v", v, err)
			continue
		}
		if got.Host != c.Host || got.Port != 5433 || got.User != c.User || got.Password != v || got.Database != c.Database || string(got.SSLMode) != "require" {
			t.Errorf("%q: read as host %q port %d user %q password %q database %q sslmode %q",
				v, got.Host, got.Port, got.User, got.Password, got.Database, got.SSLMode)
		}
	}
}

func TestConnectionStringWithoutPassword(t *testing.T) {
	c := DatabaseConfig{Host: "db.example", Port: 5433, User: "u x", Password: "never-shown", Database: "d", SSLMode: "require"}
	if got, want := c.ConnectionStringWithoutPassword(), `host='db.example' port=5433 user='u x' dbname='d' sslmode='require'`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
