package cli

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUninitializedSQLiteStoreNamesStoreInit(t *testing.T) {
	p, _ := profileFixture(t)
	p.Type = "sqlite"
	p.Connection.Database = filepath.Join(t.TempDir(), "store.db")
	testUninitializedStore(t, p, func() *sql.DB {
		db, _, err := SqliteConnection(p)
		require.NoError(t, err)
		return db
	})
}

// The empty database is this test's own: the shared one already has tables.
func TestUninitializedMySQLStoreNamesStoreInit(t *testing.T) {
	p, _ := mysqlProfile(t)
	suffix := make([]byte, 8)
	_, err := rand.Read(suffix)
	require.NoError(t, err)
	name := "capsule_cli_uninit_" + hex.EncodeToString(suffix)
	admin, _, err := mysqlConnection(p)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	// name is generated above; an identifier cannot be a query parameter.
	_, err = admin.ExecContext(t.Context(), "CREATE DATABASE "+name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.Exec("DROP DATABASE " + name)
		require.NoError(t, err)
	})
	p.Connection.Database = name
	testUninitializedStore(t, p, func() *sql.DB {
		db, _, err := mysqlConnection(p)
		require.NoError(t, err)
		return db
	})
}

func testUninitializedStore(t *testing.T, p Profile, open func() *sql.DB) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, SaveProfile(p, false))
	request := filepath.Join(t.TempDir(), "request.json")
	require.NoError(t, os.WriteFile(request, requestFixture(t), 0o600))
	id := strings.Repeat("ab", 32)
	publish := []string{"publish", "--profile", p.Name, "--request", request}
	list := []string{"cll", "list", "--profile", p.Name}
	get := []string{"get", "--profile", p.Name, "--capsule-id", id}
	refused := func(args []string, missing string) {
		t.Helper()
		code, _, stderr := runCapsulectl(t, args...)
		assert.Equal(t, 1, code, args)
		assert.Contains(t, stderr, "store is not initialized: "+missing, args)
		assert.Contains(t, stderr, "capsulectl store init --profile "+p.Name, args)
	}
	suppressed := func(args []string) {
		t.Helper()
		code, _, stderr := runCapsulectl(t, args...)
		assert.Equal(t, 1, code, args)
		assert.Contains(t, stderr, "sensitive details suppressed", args)
		assert.NotContains(t, stderr, "store init", args)
	}
	db := open()
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), query, args...)
		require.NoError(t, err)
	}

	// An empty store.
	refused(publish, "it has no log "+strconv.Quote(p.LogID))
	refused(list, "it has no log "+strconv.Quote(p.LogID))
	refused(get, "it has no artifact tables")

	code, _, stderr := runCapsulectl(t, "store", "init", "--profile", p.Name)
	require.Equal(t, 0, code, stderr)
	code, _, stderr = runCapsulectl(t, publish...)
	require.Equal(t, 0, code, stderr)

	// An initialized store that lacks a record is not an uninitialized one.
	suppressed(get)

	// The schema is there, but not this log.
	other := append(append([]string{}, list...), "--log-id", "other-log")
	refused(other, `it has no log "other-log"`)

	// Entries without their metadata are damage, not a new store.
	exec("DELETE FROM cll_meta WHERE log_id=?", p.LogID)
	suppressed(list)
	suppressed(publish)
	exec("DROP TABLE cll_meta")
	suppressed(list)

	// Unreadable metadata likewise.
	exec("DELETE FROM cll_entries")
	exec("DELETE FROM cll_nodes")
	code, _, stderr = runCapsulectl(t, "store", "init", "--profile", p.Name)
	require.Equal(t, 0, code, stderr)
	exec("UPDATE cll_meta SET state=? WHERE log_id=?", []byte("not json"), p.LogID)
	suppressed(list)
}

func TestStoreInitHelpClaimsNoProfileWrite(t *testing.T) {
	out, err := invoke(t, "", "store", "init", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "Initialize the profile's artifact and CLL store")
	assert.NotContains(t, out, "store_id")
}
