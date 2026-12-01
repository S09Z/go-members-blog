package db

import "testing"

func TestMigrations_AuthTablesExist(t *testing.T) {
	pool := NewTestDB(t)
	for _, table := range []string{"members", "sessions", "email_tokens"} {
		if !tableExists(t, pool, table) {
			t.Errorf("table %s does not exist", table)
		}
	}
}
