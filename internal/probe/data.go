package probe

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// postgres signs in and asks SELECT 1. Rules: connections, lag, query.
func postgres(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	host, p := split(t.Address, cmp.Or(t.Port, "5432"))
	mode := map[string]string{"require": "require", "off": "disable"}[t.TLS]
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(t.User, t.Password),
		Host:     net.JoinHostPort(host, p),
		Path:     cmp.Or(t.Database, "postgres"),
		RawQuery: url.Values{"sslmode": {cmp.Or(mode, "prefer")}, "application_name": {"chowkidar"}}.Encode(),
	}
	c, err := pgx.Connect(ctx, u.String())
	if err != nil {
		return err
	}
	defer func() { _ = c.Close(context.WithoutCancel(ctx)) }()
	var version string
	if err := c.QueryRow(ctx, `SHOW server_version`).Scan(&version); err != nil {
		return err
	}
	s.fact("Version", "%s", version)
	if _, on := s.want("connections"); on {
		var used, most float64
		if err := c.QueryRow(ctx, `SELECT count(*)::float8, current_setting('max_connections')::float8 FROM pg_stat_activity`).Scan(&used, &most); err != nil {
			return err
		}
		s.fact("Connections", "%.0f of %.0f", used, most)
		s.under("connections", "the number of connections", 100*used/most, "%")
	}
	if _, on := s.want("lag"); on {
		// On a primary, ask each standby; on a standby, ask how old its last change is.
		var lag float64
		err := c.QueryRow(ctx, `SELECT CASE WHEN pg_is_in_recovery()
			THEN CASE WHEN pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0 ELSE coalesce(extract(epoch FROM now() - pg_last_xact_replay_timestamp()), 0) END
			ELSE coalesce((SELECT extract(epoch FROM max(replay_lag)) FROM pg_stat_replication), 0) END::float8`).Scan(&lag)
		if err != nil {
			return err
		}
		behind := time.Duration(lag * float64(time.Second))
		s.fact("Standby behind by", "%s", short(behind))
		s.within("lag", "catching up on the standby", behind)
	}
	if want, on := s.want("query"); on && t.Query != "" {
		// Read-only, so a check can never change anything.
		tx, err := c.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
		rows, err := tx.Query(ctx, t.Query)
		if err != nil {
			return err
		}
		vals, err := pgx.CollectOneRow(rows, func(r pgx.CollectableRow) ([]any, error) { return r.Values() })
		if err != nil {
			return err
		}
		compare(s, fmt.Sprint(vals[0]), want)
	}
	return nil
}

func compare(s *seen, got, want string) {
	s.fact("Query result", "%s", got)
	if got != want {
		s.fail("the query returned %s, expected %s", got, want)
	}
}

// mysqlDB signs in to MySQL or MariaDB. Rules: connections, lag, query.
func mysqlDB(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	host, p := split(t.Address, cmp.Or(t.Port, "3306"))
	cfg := mysqldriver.NewConfig()
	cfg.Net, cfg.Addr, cfg.User, cfg.Passwd, cfg.DBName = "tcp", net.JoinHostPort(host, p), t.User, t.Password, t.Database
	cfg.TLSConfig = cmp.Or(map[string]string{"require": "true", "off": "false"}[t.TLS], "preferred")
	if t.TLS == "require" && t.SkipVerify {
		cfg.TLSConfig = "skip-verify"
	}
	link, err := mysqldriver.NewConnector(cfg)
	if err != nil {
		return err
	}
	db := sql.OpenDB(link)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	var version string
	if err := db.QueryRowContext(ctx, `SELECT VERSION()`).Scan(&version); err != nil {
		return err
	}
	s.fact("Version", "%s", version)
	if _, on := s.want("connections"); on {
		var name string
		var used, most float64
		err := errors.Join(
			db.QueryRowContext(ctx, `SHOW GLOBAL STATUS LIKE 'Threads_connected'`).Scan(&name, &used),
			db.QueryRowContext(ctx, `SHOW GLOBAL VARIABLES LIKE 'max_connections'`).Scan(&name, &most))
		if err != nil {
			return err
		}
		s.fact("Connections", "%.0f of %.0f", used, most)
		s.under("connections", "the number of connections", 100*used/most, "%")
	}
	if _, on := s.want("lag"); on {
		behind, err := replicaLag(ctx, db)
		if err != nil {
			return err
		}
		s.fact("Replica behind by", "%s", short(behind))
		s.within("lag", "catching up on the replica", behind)
	}
	if want, on := s.want("query"); on && t.Query != "" {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		var got sql.NullString
		if err := tx.QueryRowContext(ctx, t.Query).Scan(&got); err != nil {
			return err
		}
		compare(s, got.String, want)
	}
	return nil
}

// replicaLag reads one column out of a row whose shape differs between versions.
func replicaLag(ctx context.Context, db *sql.DB) (time.Duration, error) {
	rows, err := db.QueryContext(ctx, `SHOW REPLICA STATUS`)
	if err != nil {
		if rows, err = db.QueryContext(ctx, `SHOW SLAVE STATUS`); err != nil {
			return 0, err
		}
	}
	defer func() { _ = rows.Close() }()
	names, err := rows.Columns()
	if err != nil || !rows.Next() {
		return 0, errors.Join(err, rows.Err(), errors.New("it isn't a replica"))
	}
	vals, into := make([]sql.NullString, len(names)), make([]any, len(names))
	for i := range vals {
		into[i] = &vals[i]
	}
	if err := rows.Scan(into...); err != nil {
		return 0, err
	}
	for i, n := range names {
		if n == "Seconds_Behind_Source" || n == "Seconds_Behind_Master" {
			if !vals[i].Valid {
				return 0, errors.New("the replica has stopped")
			}
			return time.ParseDuration(vals[i].String + "s")
		}
	}
	return 0, errors.New("the server didn't say how far behind it is")
}

// redis speaks its small protocol directly. Rules: memory, evicted.
func redis(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	host, p := split(t.Address, cmp.Or(t.Port, "6379"))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, p))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if end, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(end)
	}
	if t.TLS == "require" {
		conn = tls.Client(
			conn,
			&tls.Config{ServerName: host, InsecureSkipVerify: t.SkipVerify, MinVersion: tls.VersionTLS12},
		) // #nosec G402 -- a setting, off by default
	}
	in := bufio.NewReader(conn)
	if t.Password != "" {
		args := []string{"AUTH", t.Password}
		if t.User != "" {
			args = []string{"AUTH", t.User, t.Password}
		}
		if _, err := redisCall(conn, in, args...); err != nil {
			return err
		}
	}
	if pong, err := redisCall(conn, in, "PING"); err != nil || pong != "PONG" {
		return errors.Join(err, errors.New("no response to PING"))
	}
	info, err := redisCall(conn, in, "INFO")
	if err != nil {
		return err
	}
	stats := map[string]string{}
	for line := range strings.SplitSeq(info, "\r\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			stats[k] = v
		}
	}
	num := func(k string) float64 { n, _ := strconv.ParseFloat(stats[k], 64); return n }
	s.fact("Version", "%s", cmp.Or(stats["valkey_version"], stats["redis_version"]))
	s.fact("Memory", "%s", stats["used_memory_human"])
	s.fact("Clients", "%s", stats["connected_clients"])
	most := num("maxmemory")
	if most == 0 {
		most = num("total_system_memory")
	}
	if most > 0 {
		s.under("memory", "memory usage", 100*num("used_memory")/most, "%")
	}
	if up := num("uptime_in_seconds") / 60; up > 0 {
		s.under("evicted", "evictions per minute", num("evicted_keys")/up, "")
	}
	return nil
}

func redisCall(w io.Writer, in *bufio.Reader, args ...string) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	if _, err := io.WriteString(w, b.String()); err != nil {
		return "", err
	}
	line, err := in.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return "", errors.New("the server isn't a Redis server")
	}
	switch line[0] {
	case '+':
		return line[1:], nil
	case '-':
		return "", errors.New(line[1:])
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil || n < 0 || n > pageLimit {
			return "", errors.New("the response can't be read")
		}
		buf := make([]byte, n+2)
		_, err = io.ReadFull(in, buf)
		return string(buf[:n]), err
	}
	return "", errors.New("the server isn't a Redis server")
}

// mongoDB signs in and pings. Rule: primary.
func mongoDB(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	host, p := split(t.Address, cmp.Or(t.Port, "27017"))
	o := options.Client().SetHosts([]string{net.JoinHostPort(host, p)}).SetDirect(true).SetAppName("chowkidar")
	if t.User != "" {
		o.SetAuth(options.Credential{Username: t.User, Password: t.Password, AuthSource: cmp.Or(t.Database, "admin")})
	}
	if t.TLS == "require" {
		o.SetTLSConfig(
			&tls.Config{InsecureSkipVerify: t.SkipVerify, MinVersion: tls.VersionTLS12},
		) // #nosec G402 -- a setting, off by default
	}
	c, err := mongo.Connect(o)
	if err != nil {
		return err
	}
	defer func() { _ = c.Disconnect(context.WithoutCancel(ctx)) }()
	var hello struct {
		Primary           string `bson:"primary"`
		SetName           string `bson:"setName"`
		IsWritablePrimary bool   `bson:"isWritablePrimary"`
	}
	if err := c.Database("admin").RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&hello); err != nil {
		return err
	}
	if err := c.Ping(ctx, nil); err != nil {
		return err
	}
	if hello.SetName != "" {
		s.fact("Primary", "%s", cmp.Or(hello.Primary, "none"))
	}
	if _, on := s.want("primary"); on && hello.Primary == "" && !hello.IsWritablePrimary {
		s.fail("the replica set has no primary")
	}
	return nil
}
