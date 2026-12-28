// Command load fills the database of the lab with 30 days of ten busy VMs, connects ten
// pretend agents with 30 containers each, and measures how the hub answers.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"myvm/internal/agent"
	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/wire"
)

const (
	vms        = 10
	containers = 30
	days       = 30
	stopsEach  = 50 // per container name, the most that is kept
	viewers    = 5  // open pages
	measure    = 40 * time.Second
)

func must[T any](v T, err error) T {
	check(err)
	return v
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	log.SetFlags(0)
	ctx := context.Background()
	web, agents := os.Getenv("LOAD_WEB"), os.Getenv("LOAD_AGENTS")
	db := must(pgxpool.New(ctx, os.Getenv("LOAD_DB")))
	s := must(store.Open(ctx, os.Getenv("LOAD_DB")))

	// The hub runs before anything is there, so the VMs have to enrol like real ones.
	var links []*agent.Link
	ids := make([]string, vms)
	for i := range vms {
		name, token := fmt.Sprintf("load-%d", i+1), secret.NewToken()
		check(s.AllowEnrolment(ctx, secret.HashToken(token), name, time.Now().Add(time.Hour)))
		l := must(agent.NewLink(agents))
		l.Token, l.Dir, l.Log = token, must(os.MkdirTemp("", "load")), slog.New(slog.DiscardHandler)
		l.Hello = wire.Hello{Protocol: wire.Protocol, Version: "load", Mode: "monitor"}
		l.Spool = must(agent.OpenSpool(filepath.Join(l.Dir, "records"), l.Log))
		var beat atomic.Pointer[wire.Beat]
		beat.Store(measurement(i))
		news := make(chan struct{}, 1)
		l.Latest, l.News = beat.Load, news
		go func() {
			time.Sleep(rand.N(10 * time.Second))
			for range time.Tick(10 * time.Second) {
				beat.Store(measurement(i))
				news <- struct{}{}
			}
		}()
		go func() {
			for t := range time.Tick(time.Minute) {
				l.Spool.Add(wire.Record{Key: fmt.Sprint("m", t.Unix()), Minute: &wire.Minute{At: t.Add(-time.Minute).UnixMilli(), CPU: 20, RAM: 50, Disk: 30}})
			}
		}()
		go l.Run(ctx)
		links = append(links, l)
	}
	for i := range vms {
		for ids[i] == "" {
			err := db.QueryRow(ctx, `SELECT id FROM vm WHERE name = $1 AND last_seen_at IS NOT NULL`, fmt.Sprintf("load-%d", i+1)).Scan(&ids[i])
			if err != nil {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
	session := secret.NewToken()
	check(s.OpenSession(ctx, secret.HashToken(session), secret.HashToken("load"), "load", time.Now().Add(time.Hour)))
	// Otherwise the hub removes every log older than the usual 7 days while this runs.
	keep := must(http.NewRequest(http.MethodPut, web+"/api/settings/log-days", strings.NewReader(fmt.Sprintf(`{"days":%d}`, days))))
	keep.AddCookie(&http.Cookie{Name: "__Host-myvm", Value: session})
	keep.Header.Set("Origin", os.Getenv("LOAD_ORIGIN"))
	keep.Header.Set("Content-Type", "application/json")
	if res := must(http.DefaultClient.Do(keep)); res.StatusCode != http.StatusNoContent {
		log.Fatalf("keeping logs for %d days: %s", days, res.Status)
	}

	began := time.Now()
	fill(ctx, db, ids)
	fmt.Printf("history written in %.0f s\n", time.Since(began).Seconds())
	began = time.Now()
	check(s.TidyMonitor(ctx, time.Now(), days*24*time.Hour))
	fmt.Printf("hourly cleanup, first time: %d ms\n", time.Since(began).Milliseconds())
	began = time.Now()
	check(s.TidyMonitor(ctx, time.Now(), days*24*time.Hour))
	fmt.Printf("hourly cleanup, after that: %d ms\n", time.Since(began).Milliseconds())
	for _, q := range []string{"stop", "usage_minute", "usage_hour", "alert"} {
		var rows, mb float64
		check(db.QueryRow(ctx, `SELECT (SELECT count(*) FROM `+q+`)::float8, pg_total_relation_size($1)::float8 / 1048576`, q).Scan(&rows, &mb))
		fmt.Printf("table %-13s %8.0f rows %7.1f MB\n", q, rows, mb)
	}
	var mb float64
	check(db.QueryRow(ctx, `SELECT pg_database_size(current_database())::float8 / 1048576`).Scan(&mb))
	fmt.Printf("database %.0f MB\n", mb)

	var failed atomic.Int64
	get := func(path string) *http.Response {
		req := must(http.NewRequest(http.MethodGet, web+path, nil))
		req.AddCookie(&http.Cookie{Name: "__Host-myvm", Value: session})
		at := time.Now()
		res := must(http.DefaultClient.Do(req))
		if res.StatusCode != http.StatusOK {
			failed.Add(1)
			fmt.Printf("%s %s: %s after %d ms\n", at.Format(time.TimeOnly), path, res.Status, time.Since(at).Milliseconds())
		}
		return res
	}
	var traffic atomic.Int64
	for range viewers {
		go func() {
			req := must(http.NewRequest(http.MethodGet, web+"/api/live", nil))
			req.AddCookie(&http.Cookie{Name: "__Host-myvm", Value: session})
			req.Header.Set("Accept-Encoding", "gzip") // set by hand, so that the size on the line is counted
			res := must(http.DefaultClient.Do(req))
			b := make([]byte, 32<<10)
			for {
				n, err := res.Body.Read(b)
				traffic.Add(int64(n))
				if err != nil {
					return
				}
			}
		}()
	}
	var lastStop int64
	check(db.QueryRow(ctx, `SELECT max(id) FROM stop`).Scan(&lastStop))
	paths := []string{"/api/alerts", "/api/audit", "/api/settings", "/api/vms/load-3/usage?range=1h", "/api/vms/load-3/usage?range=24h", "/api/vms/load-3/usage?range=7d",
		"/api/vms/load-3/usage?range=90d", "/api/vms/load-3/containers/app-7/stops", fmt.Sprint("/api/stops/", lastStop)}
	took := make([][]float64, len(paths)+1)
	time.Sleep(12 * time.Second) // every agent has reported by now
	traffic.Store(0)
	var wg sync.WaitGroup
	var mu sync.Mutex
	end := time.Now().Add(measure)
	for i := range paths {
		wg.Go(func() {
			for time.Now().Before(end) {
				at := time.Now()
				res := get(paths[i])
				_, _ = io.Copy(io.Discard, res.Body)
				res.Body.Close()
				ms := float64(time.Since(at).Microseconds()) / 1000
				mu.Lock()
				took[i] = append(took[i], ms)
				mu.Unlock()
				time.Sleep(200 * time.Millisecond)
			}
		})
	}
	wg.Go(func() { // opening a page
		for time.Now().Before(end) {
			at := time.Now()
			res := get("/api/live")
			for in := bufio.NewReader(res.Body); ; {
				if line, err := in.ReadString('\n'); err != nil || line == "\n" { // the end of the first event
					break
				}
			}
			res.Body.Close()
			mu.Lock()
			took[len(paths)] = append(took[len(paths)], float64(time.Since(at).Microseconds())/1000)
			mu.Unlock()
			time.Sleep(time.Second)
		}
	})
	wg.Wait()
	for i, t := range took {
		name := "/api/live, first event"
		if i < len(paths) {
			name = paths[i]
		}
		slices.Sort(t)
		at := func(q float64) float64 { return t[int(math.Min(float64(len(t))*q, float64(len(t)-1)))] }
		fmt.Printf("%-42s %4d times  middle %6.1f ms  95%% %6.1f ms  worst %6.1f ms\n", name, len(t), at(.5), at(.95), at(1))
	}
	fmt.Printf("failed answers: %d\n", failed.Load())
	fmt.Printf("one open page receives %.1f KB a minute\n", float64(traffic.Load())/viewers/1024/measure.Minutes())
	if len(os.Args) > 1 { // stay connected, so that the memory can be read
		time.Sleep(must(time.ParseDuration(os.Args[1])))
	}
}

func measurement(vm int) *wire.Beat {
	b := &wire.Beat{OS: "Debian 13", Cores: 4, CPUPct: 20 + rand.Float64()*10, RAMUsedMB: 4000 + rand.Int64N(200), RAMTotalMB: 8000, DiskUsedMB: 30000, DiskTotalMB: 100000, Images: 40,
		Networks: []wire.Network{{Name: "front", Driver: "bridge", Containers: 15}, {Name: "back", Driver: "bridge", Containers: 15}}}
	for i := range containers {
		b.Containers = append(b.Containers, wire.Container{
			ID: fmt.Sprintf("%02d%062d", vm, i), Name: fmt.Sprint("app-", i), Image: "registry.example.com/shop/app:1.4.2", State: "running",
			CPUPct: math.Round(rand.Float64()*30) / 10, RAMMB: math.Round(50 + rand.Float64()*200), Since: 1_790_000_000_000, Networks: []string{"front"},
		})
	}
	return b
}

var words = []string{"request", "order", "customer", "payment", "timeout", "retry", "cache", "database", "connection", "refused", "GET", "POST", "/api/v1/orders", "/api/v1/stock", "200", "404", "500", "ms", "worker", "queue"}

func fill(ctx context.Context, db *pgxpool.Pool, ids []string) {
	now := time.Now().Truncate(time.Minute)
	_, err := db.Exec(ctx, `INSERT INTO usage_minute (vm_id, at, cpu, ram, disk)
		SELECT v, t, 20 + random() * 30, 50 + random() * 10, 30 FROM unnest($1::text[]::uuid[]) v, generate_series($2::timestamptz, $3, '1 minute') t ON CONFLICT DO NOTHING`,
		ids, now.Add(-store.KeepMinutes), now.Add(-time.Hour))
	check(err)
	_, err = db.Exec(ctx, `INSERT INTO usage_hour (vm_id, at, cpu, ram, disk, n)
		SELECT v, t, 20 + random() * 30, 50 + random() * 10, 30, 60 FROM unnest($1::text[]::uuid[]) v, generate_series(date_trunc('hour', $2::timestamptz), $3, '1 hour') t ON CONFLICT DO NOTHING`,
		ids, now.Add(-store.KeepHours+time.Hour), now.Add(-store.KeepMinutes))
	check(err)
	var wg sync.WaitGroup
	for vm, id := range ids {
		wg.Go(func() {
			rows := make([][]any, 0, 100)
			flush := func() {
				_, err := db.CopyFrom(ctx, pgx.Identifier{"stop"}, []string{"vm_id", "key", "container_id", "name", "image", "at", "reason", "exit_code", "logs", "ram", "log_error", "alerted"}, pgx.CopyFromRows(rows))
				check(err)
				rows = rows[:0]
			}
			for i := range containers * stopsEach {
				at := now.Add(-time.Duration(rand.Int64N(int64(days * 24 * time.Hour))))
				reason, code := "crash", 1
				if i%3 == 0 {
					reason, code = "done", 0
				}
				lines := make([]wire.Line, 200)
				for n := range lines {
					text := ""
					for len(text) < 110 {
						text += words[rand.IntN(len(words))] + fmt.Sprintf(" %x ", rand.Uint32N(1<<20))
					}
					lines[n] = wire.Line{At: at.UnixMilli() - int64(200-n)*900, Level: "info", Text: text}
				}
				ram := make([]wire.Point, 60)
				for n := range ram {
					v := 100 + rand.Float64()*50
					ram[n] = wire.Point{T: at.UnixMilli() - int64(60-n)*10000, V: &v}
				}
				rows = append(rows, []any{id, fmt.Sprint("load", i), fmt.Sprintf("%02d%062d", vm, i%containers), fmt.Sprint("app-", i%containers), "registry.example.com/shop/app:1.4.2", at, reason, code,
					string(must(json.Marshal(lines))), string(must(json.Marshal(ram))), "", true})
				if len(rows) == 100 {
					flush()
				}
			}
			flush()
			_, err := db.Exec(ctx, `INSERT INTO alert (vm_id, kind, subject, reason, value, at, resolved_at, told_at, sent_to)
				SELECT $1, 'container-stopped', 'app-' || (n % 30), 'crash', 1, now() - n * interval '1 hour', now() - n * interval '1 hour' + interval '5 minutes', now(), '{Telegram}' FROM generate_series(1, 720) n`, id)
			check(err)
		})
	}
	wg.Wait()
}
