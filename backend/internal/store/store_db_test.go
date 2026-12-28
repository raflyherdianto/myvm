//go:build db

package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"

	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/store/storetest"
	"myvm/internal/wire"
)

var ctx = context.Background()

func TestMigrateCanRunAgainAndAtTheSameTime(t *testing.T) {
	_, admin := storetest.New(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := store.Migrate(ctx, admin, storetest.AppPassword()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestTheHubAccountCannotChangeStructureOrHistory(t *testing.T) {
	s, admin := storetest.New(t)
	if err := s.Record(ctx, store.AuditEntry{Action: "login", OK: true}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("pgx", storetest.AppURL(admin))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE x (a int)`, `DROP TABLE admin`, `ALTER TABLE admin ADD x int`, `TRUNCATE session`,
		`UPDATE audit SET ok = false`, `DELETE FROM audit`, `UPDATE goose_db_version SET is_applied = false`,
		`CREATE ROLE y`, `ALTER ROLE myvm_app SUPERUSER`, `SELECT * FROM pg_authid`, `COPY audit TO PROGRAM 'id'`, `CREATE DATABASE z`,
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}
}

func TestAnActionIsRecordedBeforeItsResult(t *testing.T) {
	s, _ := storetest.New(t)
	vm := "vm-2"
	id, err := s.RecordStart(ctx, store.AuditEntry{Action: "stop", Subject: "web", VM: &vm, IP: "203.0.113.1"})
	if err != nil {
		t.Fatal(err)
	}
	look := func() store.AuditEntry {
		t.Helper()
		list, err := s.Audit(ctx, 10)
		if err != nil || len(list) != 1 {
			t.Fatalf("%+v %v", list, err)
		}
		return list[0]
	}
	if e := look(); e.OK || !e.Unknown || e.Subject != "web" {
		t.Errorf("before the result: %+v", e)
	}
	if err := s.RecordResult(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if e := look(); !e.OK || e.Unknown || e.Action != "stop" || e.Subject != "web" || *e.VM != vm || e.IP != "203.0.113.1" {
		t.Errorf("after the result: %+v", e)
	}
	if err := s.RecordResult(ctx, id, false); err == nil {
		t.Error("a result was replaced")
	}
}

func TestEnrolmentTokenWorksOnce(t *testing.T) {
	s, _ := storetest.New(t)
	token, now := secret.HashToken("t"), time.Now()
	if err := s.AllowEnrolment(ctx, token, "vm-2", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := range 10 {
		wg.Go(func() {
			_, err := s.Enrol(ctx, token, secret.HashToken(fmt.Sprint("c", i)), now)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				won++
			} else if !errors.Is(err, store.ErrNotFound) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d agents used one token", won)
	}
	if err := s.AllowEnrolment(ctx, secret.HashToken("u"), "vm-2", now.Add(time.Minute)); !errors.Is(err, store.ErrTaken) {
		t.Errorf("a name in use was given out again: %v", err)
	}
}

func TestEnrolmentTokenExpiresAndIsReplaced(t *testing.T) {
	s, _ := storetest.New(t)
	now := time.Now()
	old, fresh := secret.HashToken("old"), secret.HashToken("fresh")
	if err := errors.Join(s.AllowEnrolment(ctx, old, "vm-2", now.Add(10*time.Minute)), s.AllowEnrolment(ctx, fresh, "vm-2", now.Add(10*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enrol(ctx, old, []byte("c"), now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a replaced token works: %v", err)
	}
	if _, err := s.Enrol(ctx, fresh, []byte("c"), now.Add(11*time.Minute)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an expired token works: %v", err)
	}
	if v, err := s.Enrol(ctx, fresh, []byte("c"), now.Add(9*time.Minute)); err != nil || v.Name != "vm-2" {
		t.Errorf("%+v %v", v, err)
	}
}

func TestVMsKeepTheirTagAndCanBeRevoked(t *testing.T) {
	s, _ := storetest.New(t)
	now := time.Now()
	add := func(name string) store.VM {
		t.Helper()
		token := secret.HashToken(name)
		if err := s.AllowEnrolment(ctx, token, name, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		v, err := s.Enrol(ctx, token, secret.HashToken("c-"+name), now)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	a := add("vm-2")
	hub, err := s.EnrolHub(ctx, "vm-1", secret.HashToken("c1"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.EnrolHub(ctx, "other-name", secret.HashToken("c2"))
	if err != nil || again.ID != hub.ID || again.Name != "vm-1" {
		t.Errorf("the hub VM was registered twice: %+v %v", again, err)
	}
	if _, err := s.VMByCredential(ctx, secret.HashToken("c1")); !errors.Is(err, store.ErrNotFound) {
		t.Error("the replaced credential still works")
	}
	if a.Tag != 0 || hub.Tag != 1 {
		t.Errorf("tags = %d, %d", a.Tag, hub.Tag)
	}
	if err := s.DescribeVM(ctx, a.ID, "Shop", "terminal"); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeVM(ctx, "vm-2"); err != nil {
		t.Fatal(err)
	}
	if err := s.SeeVM(ctx, secret.HashToken("c-vm-2"), now); !errors.Is(err, store.ErrNotFound) {
		t.Error("a revoked agent is still accepted")
	}
	if list, _ := s.VMs(ctx); len(list) != 1 || !list[0].IsHub {
		t.Errorf("list = %+v", list)
	}
	if back := add("vm-2"); back.ID != a.ID || back.Tag != 0 || back.Ceiling != "monitor" {
		t.Errorf("after coming back: %+v", back)
	}
}

func TestOldHistoryIsRemoved(t *testing.T) {
	s, _ := storetest.New(t)
	now := time.Now()
	vm, err := s.EnrolHub(ctx, "vm-1", []byte("c"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(key, name string, at time.Time) {
		t.Helper()
		if _, added, err := s.AddStop(ctx, vm.ID, key, wire.Stop{Name: name, At: at.UnixMilli(), Reason: "crash", Logs: []wire.Line{}, RAM: []wire.Point{}}); err != nil || !added {
			t.Fatal(added, err)
		}
	}
	add("old", "web", now.Add(-8*24*time.Hour))
	for i := range 60 {
		add(fmt.Sprint(i), "loop", now.Add(-time.Duration(i)*time.Minute))
	}
	for _, at := range []time.Time{now, now.Add(-8 * 24 * time.Hour)} {
		if err := s.AddMinute(ctx, vm.ID, wire.Minute{At: at.UnixMilli(), CPU: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.TidyMonitor(ctx, now, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	last, _, err := s.LastStops(ctx, now.Add(-30*24*time.Hour), 8)
	if err != nil || len(last) != 1 || last[0].Name != "loop" || last[0].At.UnixMilli() != now.UnixMilli() {
		t.Errorf("%+v %v", last, err)
	}
	if list, err := s.Stops(ctx, vm.ID, "loop", now.Add(-24*time.Hour)); err != nil || len(list) != 50 {
		t.Errorf("%d stops of one container, %v", len(list), err)
	}
	use, err := s.Usage(ctx, vm.ID, now.Add(-30*24*time.Hour), 31*24*time.Hour, 1)
	if err != nil || len(use) != 1 {
		t.Errorf("%+v %v", use, err)
	}
}

// The hub asks for the last stops every hour. Reading the logs of all the others too once
// made PostgreSQL run out of memory.
func TestLastStopsReadsOnlyTheLogsItReturns(t *testing.T) {
	s, admin := storetest.New(t)
	now := time.Now()
	vm, err := s.EnrolHub(ctx, "vm-1", []byte("c"))
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"web", "web", "db", "web"} {
		lines := []wire.Line{{Text: "first"}, {Text: "second"}, {Text: fmt.Sprint("stop ", i)}}
		if _, _, err := s.AddStop(ctx, vm.ID, fmt.Sprint(i), wire.Stop{Name: name, At: now.Add(time.Duration(i) * time.Minute).UnixMilli(), Reason: "crash", Logs: lines, RAM: []wire.Point{}}); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("pgx", admin)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Reading one of these as a list of lines is an error.
	if _, err := db.ExecContext(ctx, `UPDATE stop SET logs = '{}' WHERE key IN ('0', '1')`); err != nil {
		t.Fatal(err)
	}
	last, ends, err := s.LastStops(ctx, now.Add(-time.Hour), 2)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for i, l := range last {
		for _, line := range ends[i] {
			got[l.Name] += line.Text + ","
		}
	}
	if want := map[string]string{"web": "second,stop 3,", "db": "second,stop 2,"}; !maps.Equal(got, want) || len(last) != 2 {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMinutesBecomeHoursAndTheChartsAgree(t *testing.T) {
	s, _ := storetest.New(t)
	now := time.Now()
	vm, err := s.EnrolHub(ctx, "vm-1", []byte("c"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(at time.Time, cpu float64) {
		t.Helper()
		if err := s.AddMinute(ctx, vm.ID, wire.Minute{At: at.UnixMilli(), CPU: cpu, RAM: 50, Disk: 5}); err != nil {
			t.Fatal(err)
		}
	}
	day := func(ago int) (float64, bool) {
		t.Helper()
		from := now.Truncate(time.Hour).Add(-time.Duration(ago) * 24 * time.Hour)
		use, err := s.Usage(ctx, vm.ID, from, 24*time.Hour, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(use) == 0 {
			return 0, false
		}
		return use[0].CPU, true
	}
	old, new := now.Truncate(time.Hour).Add(-10*24*time.Hour), now.Truncate(time.Hour).Add(-2*24*time.Hour)
	for i := range 60 { // one full hour at 10, and 20 minutes of the next at 70
		add(old.Add(time.Duration(i)*time.Minute), 10)
		add(new.Add(time.Duration(i)*time.Minute), 10)
	}
	for i := range 20 {
		add(old.Add(time.Duration(60+i)*time.Minute), 70)
		add(new.Add(time.Duration(60+i)*time.Minute), 70)
	}
	for range 2 { // running twice changes nothing
		if err := s.TidyMonitor(ctx, now, 7*24*time.Hour); err != nil {
			t.Fatal(err)
		}
		for _, ago := range []int{10, 2} {
			if v, ok := day(ago); !ok || v < 24.99 || v > 25.01 {
				t.Errorf("%d days ago: %v %v, want 25", ago, v, ok)
			}
		}
	}
	// An agent that was cut off delivers the rest of an hour later.
	for i := range 40 {
		add(new.Add(time.Duration(80+i)*time.Minute), 70)
	}
	if err := s.TidyMonitor(ctx, now.Add(5*24*time.Hour+2*time.Hour), 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if v, ok := day(10); !ok || v < 24.99 || v > 25.01 {
		t.Errorf("the hour changed after its minutes were gone: %v", v)
	}
	if err := s.TidyMonitor(ctx, now.Add(85*24*time.Hour), 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, ok := day(10); ok {
		t.Error("hours are kept for more than 90 days")
	}
}

func TestTwoChangesOfTheSettingsAreBothKept(t *testing.T) {
	s, _ := storetest.New(t)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if err := s.ChangeSettings(ctx, func(v *store.Settings) error { v.LimitDisk--; return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if v, err := s.Settings(ctx); err != nil || v.LimitDisk != 75 || v.LogDays != 7 || v.TelegramToken != nil {
		t.Errorf("%+v %v", v, err)
	}
}
