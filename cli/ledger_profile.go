package cli

// The `ledger` profile reads a ledger: one CLL log and one artifact store of
// the same name on one SQL database (capsule-emit docs/ledger.md). It is read
// only and goes through the two components' Go backends; no table is read here.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	aacbundle "github.com/action-state-group/agent-action-capsule/go/bundle"
	"github.com/action-state-group/agent-action-capsule/go/canonical"
	emit "github.com/action-state-group/capsule-emit/go"
	"github.com/action-state-group/capsule-emit/go/artifact"
	artifactmysql "github.com/action-state-group/capsule-emit/go/artifact/mysql"
	artifactpostgres "github.com/action-state-group/capsule-emit/go/artifact/postgres"
	artifactsqlite "github.com/action-state-group/capsule-emit/go/artifact/sqlite"
	"github.com/action-state-group/checkpointed-local-log/go/checkpoint"
	"github.com/action-state-group/checkpointed-local-log/go/cll"
	cllmysql "github.com/action-state-group/checkpointed-local-log/go/store/mysql"
	cllpostgres "github.com/action-state-group/checkpointed-local-log/go/store/postgres"
	cllsqlite "github.com/action-state-group/checkpointed-local-log/go/store/sqlite"
	driver "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/spf13/cobra"
)

// LedgerProfileType is the Profile.Type of a read-only ledger.
const LedgerProfileType = "ledger"

const (
	// A directory ledger keeps both components in one file under a fixed name,
	// so a moved directory still opens (capsule-emit docs/ledger.md).
	ledgerFile = "ledger.db"
	ledgerName = "seal"
)

var ledgerNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ledgerWords is a sentence of the built-in pack; a key it lacks is a defect
// the tests catch.
func ledgerWords(key string, values V) string {
	sentence := BuiltinWording().Entries[key]
	for name, value := range values {
		sentence = strings.ReplaceAll(sentence, "{"+name+"}", fmt.Sprint(value))
	}
	return FirstNonEmpty(sentence, key)
}

func ledgerRefusal(key string) error { return InputError(ledgerWords(key, nil)) }

// ledgerLocation is where a ledger profile's connection.database points.
type ledgerLocation struct {
	scheme string // "" for a directory, else mysql or postgres
	dir    string
	url    *url.URL
}

// parseLedgerLocation reads connection.database. A URL carries no credential:
// the profile's secret references do, so nothing printed from a profile can
// hold one. No error quotes the value.
func parseLedgerLocation(value string) (ledgerLocation, error) {
	if !strings.Contains(value, "://") {
		if value == "" {
			return ledgerLocation{}, ledgerRefusal("error.ledger.location")
		}
		return ledgerLocation{dir: value}, nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || len(u.Path) < 2 || strings.Contains(u.Path[1:], "/") || u.Fragment != "" {
		return ledgerLocation{}, ledgerRefusal("error.ledger.location")
	}
	var allowed []string
	switch u.Scheme {
	case "mysql":
		allowed = []string{"tls"}
	case "postgres", "postgresql":
		allowed = []string{"sslmode", "sslrootcert"}
	default:
		return ledgerLocation{}, ledgerRefusal("error.ledger.location")
	}
	if u.User != nil {
		return ledgerLocation{}, ledgerRefusal("error.ledger.url_credentials")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ledgerLocation{}, ledgerRefusal("error.ledger.location")
	}
	for name := range query {
		if !slices.Contains(allowed, name) {
			return ledgerLocation{}, ledgerRefusal("error.ledger.url_credentials")
		}
	}
	scheme := u.Scheme
	if scheme == "postgresql" {
		scheme = "postgres"
	}
	return ledgerLocation{scheme: scheme, url: u}, nil
}

// validateLedgerProfile checks the fields a ledger profile has.
func validateLedgerProfile(p Profile) error {
	location, err := parseLedgerLocation(p.Connection.Database)
	if err != nil {
		return err
	}
	if p.LogID != p.Namespace || !ledgerNamePattern.MatchString(p.LogID) || (location.scheme == "" && p.LogID != ledgerName) {
		return ledgerRefusal("error.ledger.name")
	}
	if p.Log != "" && p.Log != LogCLL {
		return ledgerRefusal("error.ledger.write")
	}
	return nil
}

// redactedError hides a credential a driver might quote, and keeps the cause
// for errors.Is.
type redactedError struct {
	cause  error
	secret string
}

func (e redactedError) Error() string {
	message := e.cause.Error()
	for _, form := range []string{e.secret, url.QueryEscape(e.secret), url.PathEscape(e.secret)} {
		message = strings.ReplaceAll(message, form, "[redacted]")
	}
	return message
}
func (e redactedError) Unwrap() error { return e.cause }

func redact(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	return redactedError{err, secret}
}

// openLedgerTarget opens both components of a ledger for reading. It is the
// one way a ledger profile is opened, and it refuses every use that writes.
func openLedgerTarget(ctx context.Context, p Profile, use TargetUse) (_ *Target, err error) {
	if use.writes() {
		return nil, ledgerRefusal("error.ledger.write")
	}
	if err := validateLedgerProfile(p); err != nil {
		return nil, err
	}
	location, err := parseLedgerLocation(p.Connection.Database)
	if err != nil {
		return nil, err
	}
	keys, err := ParseKeys(p.TrustedKeys)
	if err != nil {
		return nil, err
	}
	// Without pinned keys any verified signer is admitted, as the ledger's
	// writer does.
	options := []artifact.Option{artifact.Admit(artifact.ClassUnsignedCapsule, artifact.ClassEntry), artifact.MaxRecordBytes(artifact.MaxRecordBytesCeiling)}
	if len(keys) == 0 {
		options = append(options, artifact.AnySigner())
	}
	var password string
	if location.scheme != "" {
		if password, err = p.Credentials.Password.resolve(); err != nil {
			return nil, err
		}
	}
	t := &Target{Profile: p}
	defer func() {
		if err != nil {
			err = redact(errors.Join(err, t.Close()), password)
		}
	}()
	switch location.scheme {
	case "":
		err = openDirectoryLedger(t, location.dir, keys, options)
	case "mysql":
		err = openMySQLLedger(ctx, t, location.url, password, keys, options)
	default:
		err = openPostgresLedger(ctx, t, location.url, password, keys, options)
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

func openDirectoryLedger(t *Target, dir string, keys []ed25519.PublicKey, options []artifact.Option) error {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	for _, old := range []string{"ledger.jsonl", "manifest.json"} {
		if _, err := os.Lstat(filepath.Join(absolute, old)); !errors.Is(err, fs.ErrNotExist) {
			return ledgerRefusal("error.ledger.old")
		}
	}
	path := filepath.Join(absolute, ledgerFile)
	if _, err := os.Stat(path); err != nil {
		return ledgerRefusal("error.ledger.missing")
	}
	// CLL's Open makes no schema or metadata write; mode=rw never creates.
	log, err := cllsqlite.Open(path, ledgerName)
	if err != nil {
		return err
	}
	t.Log = log
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_busy_timeout=5000"}
	if t.db, err = sql.Open("sqlite", uri.String()); err != nil {
		return err
	}
	t.db.SetMaxOpenConns(1)
	t.Artifacts, err = readStore(artifactsqlite.New(t.db, ledgerName, keys, options...))
	return err
}

func openMySQLLedger(ctx context.Context, t *Target, u *url.URL, password string, keys []ed25519.PublicKey, options []artifact.Option) error {
	cfg := driver.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net, cfg.DBName = t.Profile.Credentials.Username, password, "tcp", u.Path[1:]
	cfg.Addr = u.Host
	if u.Port() == "" {
		cfg.Addr = net.JoinHostPort(u.Hostname(), "3306")
	}
	cfg.ParseTime, cfg.Loc = true, time.UTC
	cfg.TLSConfig = FirstNonEmpty(u.Query().Get("tls"), "true")
	if cfg.TLSConfig != "true" && cfg.TLSConfig != "false" {
		return ledgerRefusal("error.ledger.location")
	}
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 10*time.Second, 5*time.Minute, 30*time.Second
	dsn := cfg.FormatDSN()
	log, err := cllmysql.Open(ctx, dsn, t.Profile.LogID)
	if err != nil {
		return err
	}
	t.Log = log
	if t.db, err = sql.Open("mysql", dsn); err != nil {
		return err
	}
	t.db.SetMaxOpenConns(4)
	t.Artifacts, err = readStore(artifactmysql.New(t.db, t.Profile.Namespace, keys, options...))
	return err
}

func openPostgresLedger(ctx context.Context, t *Target, u *url.URL, password string, keys []ed25519.PublicKey, options []artifact.Option) error {
	target := *u
	if user := t.Profile.Credentials.Username; user != "" {
		target.User = url.UserPassword(user, password)
	}
	query := target.Query()
	if query.Get("sslmode") == "" {
		query.Set("sslmode", "verify-full")
		target.RawQuery = query.Encode()
	}
	config, err := pgx.ParseConfig(target.String())
	if err != nil {
		// The parse error is dropped: it may quote the connection string.
		return ledgerRefusal("error.ledger.location")
	}
	log, err := cllpostgres.Open(ctx, target.String(), t.Profile.LogID)
	if err != nil {
		return err
	}
	t.Log = log
	t.db = stdlib.OpenDB(*config)
	t.db.SetMaxOpenConns(4)
	t.Artifacts, err = readStore(artifactpostgres.New(t.db, t.Profile.Namespace, keys, options...))
	return err
}

// readStore adapts a backend to the Target's store, which a read-only use
// never writes: the write methods refuse.
func readStore[S interface {
	Get(context.Context, string) (artifact.Record, error)
}](s S, err error) (ArtifactStore, error) {
	if err != nil {
		return nil, err
	}
	return readOnlyStore{s}, nil
}

type readOnlyStore struct {
	get interface {
		Get(context.Context, string) (artifact.Record, error)
	}
}

func (s readOnlyStore) Get(ctx context.Context, id string) (artifact.Record, error) {
	return s.get.Get(ctx, id)
}
func (readOnlyStore) Init(context.Context) error { return ledgerRefusal("error.ledger.write") }
func (readOnlyStore) Put(context.Context, artifact.Record) error {
	return ledgerRefusal("error.ledger.write")
}
func (readOnlyStore) Purge(context.Context, string) error {
	return ledgerRefusal("error.ledger.write")
}

// ledgerRecord is the record of an id the log holds. An entry with no record
// is damage, not a gap.
func ledgerRecord(ctx context.Context, t *Target, id string) (artifact.Record, error) {
	r, err := t.Artifacts.Get(ctx, id)
	if errors.Is(err, artifact.ErrNotFound) {
		return artifact.Record{}, fmt.Errorf("%w: %s", artifact.ErrCorrupt, ledgerWords("error.ledger.no_record", V{"id": id}))
	}
	return r, err
}

// ledgerGet is `get` on a ledger: a record no entry names is not part of it.
func ledgerGet(ctx context.Context, t *Target, id string) (artifact.Record, error) {
	identity, err := hex.DecodeString(id)
	if err != nil {
		return artifact.Record{}, err
	}
	if _, err := t.Log.GetEntry(ctx, identity); err != nil {
		if errors.Is(err, cll.ErrNotFound) {
			return artifact.Record{}, InputError(ledgerWords("error.ledger.not_in_log", V{"id": id}))
		}
		return artifact.Record{}, err
	}
	return ledgerRecord(ctx, t, id)
}

// guardLedger refuses, on a ledger profile, every command that writes, every
// checkpoint command and every plugin command, before it reads input, loads a
// key or forwards anything.
func guardLedger(root *cobra.Command) {
	refused := map[string]string{
		"store init": "error.ledger.write", "publish": "error.ledger.write", "cll append": "error.ledger.write",
		"cll checkpoint create": "error.ledger.checkpoint", "cll checkpoint publish": "error.ledger.checkpoint",
		"cll checkpoint cadence": "error.ledger.checkpoint", "cll checkpoint status": "error.ledger.checkpoint",
		"record action": "error.ledger.write", "record answer": "error.ledger.write", "result build": "error.ledger.write",
		"bundle": "error.ledger.write", "disclose": "error.ledger.write", "permalink": "error.ledger.write",
		"countersign request": "error.ledger.write",
	}
	var walk func(*cobra.Command, []string)
	walk = func(c *cobra.Command, path []string) {
		for _, child := range c.Commands() {
			walk(child, append(path[:len(path):len(path)], child.Name()))
		}
		key := refused[strings.Join(path, " ")]
		plugin := c.Annotations[pluginAnnotation] != ""
		if plugin {
			key = "error.ledger.write"
		}
		run := c.RunE
		if key == "" || run == nil {
			return
		}
		c.RunE = func(c *cobra.Command, args []string) error {
			name := ""
			// A plugin's line, and cadence's, reach us unparsed.
			if plugin || c.DisableFlagParsing {
				name = profileInArgs(args)
			}
			if name == "" {
				if f := c.Flags().Lookup("profile"); f != nil {
					name = f.Value.String()
				}
			}
			if name != "" {
				// A profile that does not load is the command's own to report.
				if p, err := LoadProfile(name); err == nil && p.Type == LedgerProfileType {
					return ledgerRefusal(key)
				}
			}
			return run(c, args)
		}
	}
	walk(root, nil)
}

// ledgerPage is the CLL page size a ledger is verified with; tests shrink it.
var ledgerPage = cll.MaxScanLimit

// ledgerBoundTaken runs once the bound is read; a test writes there.
var ledgerBoundTaken = func() {}

// verifyLedger grades every position up to one bound by its record class.
// Only a broken binding fails; what nothing here can judge could not be
// checked, so an unsigned entry never reads as tampering.
func verifyLedger(c *cobra.Command, p Profile) (err error) {
	ctx := c.Context()
	t, err := OpenTarget(ctx, p, UseRead)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, t.Close()) }()
	// The checkpoint state is read before the bound: its stamp committed with
	// it, so it lies within.
	state, err := t.Log.LoadCLL(ctx)
	if err != nil {
		return err
	}
	counter, ok := t.Log.(cll.EntryCounter)
	if !ok {
		return errors.New("this log cannot say how many entries it has")
	}
	bound, err := counter.EntryCount(ctx)
	if err != nil {
		return err
	}
	ledgerBoundTaken()
	var latest []byte
	var covered uint64
	if state.Checkpoint != nil {
		latest, covered = state.Checkpoint.Bytes, state.Checkpoint.IndexedSeq
	}

	found := storeFindingsInput{failed: []storeCheck{}, unchecked: []storeCheck{}}
	passed, unsigned, stamped := 0, 0, latest == nil
	var position uint64
	var page []cll.Entry
	for position < bound {
		if len(page) == 0 {
			if page, err = t.Log.ScanEntries(ctx, position, ledgerPage); err != nil {
				return err
			}
		}
		if len(page) == 0 || page[0].Seq != position+1 {
			return fmt.Errorf("%w: the log's positions are not numbered from 1", cll.ErrCorrupt)
		}
		entry := page[0]
		page, position = page[1:], entry.Seq
		at := storeCheck{Sequence: entry.Seq, CapsuleID: hex.EncodeToString(entry.Value)}
		var v lineVerdict
		var missing []string
		check := "record"
		r, err := ledgerRecord(ctx, t, at.CapsuleID)
		switch {
		case errors.Is(err, artifact.ErrUntrustedSigner):
			v.unchecked = ledgerWords("finding.ledger.untrusted", nil)
		case errors.Is(err, artifact.ErrInvalid), errors.Is(err, artifact.ErrCorrupt), errors.Is(err, artifact.ErrDigestMismatch), errors.Is(err, artifact.ErrUnsupported):
			v.failed = err.Error()
		case err != nil:
			return err
		case r.Class == artifact.ClassEntry:
			v = gradeEntry(r.Capsule, at.CapsuleID)
			if v.checkpoint != nil && bytes.Equal(v.checkpoint, latest) {
				stamped = true
			}
		default:
			capsule, err := aacbundle.Decode(r.Capsule)
			if err != nil {
				v.failed = err.Error()
				break
			}
			if r.Class == artifact.ClassUnsignedCapsule {
				unsigned++
			}
			// A padding record is no capsule.
			if capsule["record_type"] != artifact.PaddingRecordType {
				v.capsule, missing = capsule, MissingBindings(r)
			}
		}
		ok := true
		if v.failed != "" {
			at.Check, at.Reason, ok = check, v.failed, false
			found.failed = append(found.failed, at)
		}
		if v.unchecked != "" {
			at.Check, at.Reason, ok = check, v.unchecked, false
			found.unchecked = append(found.unchecked, at)
		}
		for _, name := range missing {
			at.Check, at.Reason, ok = "originals", "original not retained: "+name, false
			found.unchecked = append(found.unchecked, at)
		}
		if ok {
			passed++
		}
		// A position with no capsule to check still counts as present, so a
		// child of it is no orphan.
		if v.capsule == nil {
			found.capsules = append(found.capsules, at.CapsuleID)
			found.incomplete = found.incomplete || !ok
		} else {
			found.capsules = append(found.capsules, v.capsule)
		}
		found.owners = append(found.owners, at)
		found.read = append(found.read, v.capsule != nil)
	}
	if !stamped {
		found.unchecked = append(found.unchecked, storeCheck{Sequence: covered, Check: "checkpoint_stamp", Reason: ledgerWords("finding.ledger.no_stamp", nil)})
	}
	return reportStore(c, map[string]any{
		"log_id": p.LogID, "entries": position, "records_passed": passed, "unsigned_entries": unsigned,
		"checkpoint": "not_performed: stamps are checked, the log is not replayed against them", "business_truth": "not_performed",
	}, found)
}

// lineVerdict is one position's grade. failed is a broken binding; unchecked
// is content this verifier cannot judge.
type lineVerdict struct {
	failed, unchecked string
	capsule           any
	// checkpoint is the COSE statement of a stamp that holds.
	checkpoint []byte
}

// gradeEntry grades an `entry` record, which makes no claim of its own: its
// content is judged by what it says it is.
func gradeEntry(line []byte, id string) lineVerdict {
	record, err := aacbundle.Decode(line)
	if err == nil {
		_, err = emit.DecodePayload(line) // refuses a repeated member name
	}
	if err != nil || record["capsule_id"] != id {
		return lineVerdict{unchecked: ledgerWords("finding.ledger.opaque", nil)}
	}
	switch record["kind"] {
	case "disclosure_record":
		return gradeDisclosure(record, id)
	case "checkpoint_stamp":
		return gradeStamp(line, id)
	case "checkpoint_witness_backfill":
		return gradeBackfill(line, id)
	}
	// A capsule whose signature is not one this verifier reads, or one that
	// fails the capsule checks: neither is shown to have been changed.
	return lineVerdict{unchecked: ledgerWords("finding.ledger.opaque", nil)}
}

// A disclosure record's id is the digest of its body without the signature.
func gradeDisclosure(record map[string]any, id string) lineVerdict {
	body := make(map[string]any, len(record))
	for k, v := range record {
		if k != "capsule_id" && k != "signature" && k != "key_id" {
			body[k] = v
		}
	}
	raw, err := canonical.JCS(body)
	if err != nil {
		return lineVerdict{unchecked: err.Error()}
	}
	if digest := sha256.Sum256(raw); hex.EncodeToString(digest[:]) != id {
		return lineVerdict{failed: ledgerWords("finding.ledger.binding", nil)}
	}
	envelope, _ := record["signature"].(string)
	if envelope == "" {
		return lineVerdict{unchecked: ledgerWords("finding.ledger.unsigned", nil)}
	}
	signed, err := hex.DecodeString(envelope)
	if err == nil {
		_, err = emit.VerifyEnvelope(id, signed)
	}
	if err != nil {
		return lineVerdict{unchecked: ledgerWords("finding.ledger.signature", nil)}
	}
	return lineVerdict{}
}

type stampCheckpoint struct {
	LogID     string `json:"log_id"`
	KeyID     string `json:"key_id"`
	MMRSize   uint64 `json:"mmr_size"`
	Root      string `json:"root"`
	PrevSize  uint64 `json:"prev_size"`
	PrevRoot  string `json:"prev_root"`
	Timestamp string `json:"timestamp"`
}

// gradeStamp checks a checkpoint stamp: its id is its checkpoint's digest, the
// COSE statement verifies, and the JSON checkpoint says what was signed. No Go
// verifier reads the JSON signature, so a stamp without a statement could not
// be checked.
func gradeStamp(line []byte, id string) lineVerdict {
	var stamp struct {
		Checkpoint json.RawMessage `json:"checkpoint"`
		COSE       string          `json:"checkpoint_cose"`
	}
	if err := json.Unmarshal(line, &stamp); err != nil || len(stamp.Checkpoint) == 0 {
		return lineVerdict{unchecked: ledgerWords("finding.ledger.opaque", nil)}
	}
	if digest, err := pythonDigest(stamp.Checkpoint); err != nil {
		return lineVerdict{unchecked: err.Error()}
	} else if digest != id {
		return lineVerdict{failed: ledgerWords("finding.ledger.binding", nil)}
	}
	if stamp.COSE == "" {
		return lineVerdict{unchecked: ledgerWords("finding.ledger.no_statement", nil)}
	}
	statement, err := hex.DecodeString(stamp.COSE)
	if err != nil {
		return lineVerdict{failed: ledgerWords("finding.ledger.statement", nil)}
	}
	signed, err := checkpoint.ParseRecord(statement)
	if err != nil {
		return lineVerdict{failed: ledgerWords("finding.ledger.statement", nil)}
	}
	if signed.Alg != int64(-8) {
		// An ML-DSA statement names its key by thumbprint only.
		return lineVerdict{unchecked: ledgerWords("finding.ledger.statement_key", nil)}
	}
	if err := signed.VerifySignature(); err != nil {
		return lineVerdict{failed: ledgerWords("finding.ledger.statement", nil)}
	}
	var said stampCheckpoint
	if err := json.Unmarshal(stamp.Checkpoint, &said); err != nil {
		return lineVerdict{failed: ledgerWords("finding.ledger.statement", nil)}
	}
	at, err := time.Parse(time.RFC3339Nano, said.Timestamp)
	if err != nil || said.LogID != signed.LogID || said.KeyID != signed.KeyID || said.MMRSize != signed.MMRSize ||
		said.Root != signed.Root || said.PrevSize != signed.PrevSize || said.PrevRoot != signed.PrevRoot || !at.Equal(signed.Timestamp) {
		return lineVerdict{failed: ledgerWords("finding.ledger.statement_claims", nil)}
	}
	return lineVerdict{checkpoint: statement}
}

// A witness backfill's id is the hash of its body.
func gradeBackfill(line []byte, id string) lineVerdict {
	var backfill struct {
		Stamp   json.RawMessage `json:"checkpoint_entry_digest"`
		Witness json.RawMessage `json:"witness"`
	}
	if err := json.Unmarshal(line, &backfill); err != nil || len(backfill.Stamp) == 0 || len(backfill.Witness) == 0 {
		return lineVerdict{unchecked: ledgerWords("finding.ledger.opaque", nil)}
	}
	body := append(append(append([]byte(`{"checkpoint_entry_digest":`), backfill.Stamp...), `,"witness":`...), backfill.Witness...)
	if digest, err := pythonDigest(append(body, '}')); err != nil {
		return lineVerdict{unchecked: err.Error()}
	} else if digest != id {
		return lineVerdict{failed: ledgerWords("finding.ledger.binding", nil)}
	}
	return lineVerdict{}
}

// pythonDigest is the id capsule-emit gives checkpoint bookkeeping: SHA-256 of
// Python's json.dumps(value, sort_keys=True, separators=(",", ":")), which
// escapes every non-ASCII character. A number with a fraction or exponent is
// spelled differently there, so it cannot be reproduced here.
func pythonDigest(raw []byte) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	var b strings.Builder
	if err := pythonJSON(&b, value); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), nil
}

func pythonJSON(b *strings.Builder, value any) error {
	switch v := value.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case json.Number:
		if strings.ContainsAny(v.String(), ".eE") || v.String() == "-0" {
			return errors.New("a number with a fraction or exponent cannot be reproduced")
		}
		b.WriteString(v.String())
	case string:
		pythonString(b, v)
	case []any:
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := pythonJSON(b, item); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys) // byte order is Python's code point order
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			pythonString(b, k)
			b.WriteByte(':')
			if err := pythonJSON(b, v[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return fmt.Errorf("unexpected JSON value %T", value)
	}
	return nil
}

func pythonString(b *strings.Builder, s string) {
	short := map[rune]string{'"': `\"`, '\\': `\\`, '\n': `\n`, '\r': `\r`, '\t': `\t`, '\b': `\b`, '\f': `\f`}
	b.WriteByte('"')
	for _, r := range s {
		switch escaped, ok := short[r]; {
		case ok:
			b.WriteString(escaped)
		case r >= 0x20 && r < utf8.RuneSelf-1:
			b.WriteRune(r)
		default:
			for _, unit := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(b, `\u%04x`, unit)
			}
		}
	}
	b.WriteByte('"')
}
