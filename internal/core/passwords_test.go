package core_test

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/lebmatter/invigil/internal/core"
)

// pwCore is a Core over the test database with n password slots.
func pwCore(t *testing.T, n int) *core.Core {
	t.Helper()
	setup(t)
	return core.New(tdb.DB, tdb.Queries, core.Opt{Now: clock.Now, BcryptCost: bcrypt.MinCost, PasswordChecks: n})
}

// While every slot is taken, password work waits and then is turned away
// as busy, not as a wrong password; a slot freed in time lets it through.
func TestPasswordSlotsTurnAwayWhenFull(t *testing.T) {
	c := pwCore(t, 1)
	u := mkUser(t, c, "a@example.com")
	noErr(t, c.SetPassword(u.ID, "correct-horse"))
	defer core.SetHashWait(50 * time.Millisecond)()

	release := c.HoldPasswordSlots()
	busy := func(what string, err error) {
		t.Helper()
		if !core.IsPasswordBusy(err) {
			t.Fatalf("%s while full: %v, want busy", what, err)
		}
		wantCode(t, err, 503)
	}
	_, err := c.Authenticate("a@example.com", "correct-horse")
	busy("login", err)
	_, err = c.Authenticate("nobody@example.com", "whatever1")
	busy("unknown email", err)
	busy("change password", c.ChangePassword(u.ID, "correct-horse", "battery-staple"))
	busy("set password", c.SetPassword(u.ID, "battery-staple"))
	release()

	// A wrong password is still a wrong password, not busy.
	_, err = c.Authenticate("a@example.com", "wrong-one")
	if core.IsPasswordBusy(err) {
		t.Fatal("wrong password reported as busy")
	}
	wantCode(t, err, 401)

	// A check that finds the slots full waits for one to come free.
	defer core.SetHashWait(5 * time.Second)()
	release = c.HoldPasswordSlots()
	done := make(chan error, 1)
	go func() {
		_, err := c.Authenticate("a@example.com", "correct-horse")
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	release()
	if err := <-done; err != nil {
		t.Fatalf("login after a slot came free: %v", err)
	}
	if n := c.PasswordSlotsInUse(); n != 0 {
		t.Fatalf("%d slots still held", n)
	}
}

// Many logins at once never run more than the slots allow.
func TestPasswordSlotsBoundConcurrency(t *testing.T) {
	const slots = 2
	c := pwCore(t, slots)
	u := mkUser(t, c, "a@example.com")
	noErr(t, c.SetPassword(u.ID, "correct-horse"))

	var peak atomic.Int32
	stop := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if n := int32(c.PasswordSlotsInUse()); n > peak.Load() {
				peak.Store(n)
			}
		}
	}()
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Authenticate("a@example.com", "correct-horse"); err != nil {
				t.Errorf("login: %v", err)
			}
		}()
	}
	wg.Wait()
	close(stop)
	<-watched
	if p := peak.Load(); p > slots {
		t.Fatalf("peak password checks %d, want at most %d", p, slots)
	}
}

// Without a setting there is always at least one slot.
func TestPasswordSlotsDefault(t *testing.T) {
	c := pwCore(t, 0)
	u := mkUser(t, c, "a@example.com")
	noErr(t, c.SetPassword(u.ID, "correct-horse"))
	if _, err := c.Authenticate("a@example.com", "correct-horse"); err != nil {
		t.Fatal(err)
	}
}

// Every failed login costs the same: one compare at the site's bcrypt cost,
// whether the email is unknown, the account has no password, the password
// is over-long, wrong, or the account is disabled. Otherwise the response
// time tells which emails have accounts.
func TestLoginTimingDoesNotRevealAccounts(t *testing.T) {
	const cost = bcrypt.MinCost + 2
	setup(t)
	c := core.New(tdb.DB, tdb.Queries, core.Opt{Now: clock.Now, BcryptCost: cost})
	u := mkUser(t, c, "a@example.com")
	noErr(t, c.SetPassword(u.ID, "correct-horse"))
	mkUser(t, c, "sso@example.com") // no password
	off := mkUser(t, c, "off@example.com")
	noErr(t, c.SetPassword(off.ID, "correct-horse"))
	_, err := tdb.DB.Exec(`UPDATE users SET enabled = FALSE WHERE id = $1`, off.ID)
	noErr(t, err)

	var costs []int
	c.OnPasswordCompare(func(n int) { costs = append(costs, n) })
	long := strings.Repeat("x", 100)
	for _, tc := range []struct {
		name, email, password string
		ok                    bool
	}{
		{"unknown email", "nobody@example.com", "correct-horse", false},
		{"unknown email, over-long password", "nobody@example.com", long, false},
		{"account without a password", "sso@example.com", "correct-horse", false},
		{"over-long password", "a@example.com", long, false},
		{"wrong password", "a@example.com", "wrong-horse", false},
		{"disabled account", "off@example.com", "correct-horse", false},
		{"right password", "a@example.com", "correct-horse", true},
	} {
		costs = nil
		_, err := c.Authenticate(tc.email, tc.password)
		if tc.ok {
			noErr(t, err)
		} else {
			wantMsg(t, err, 401, "Invalid email or password")
		}
		if len(costs) != 1 || costs[0] != cost {
			t.Errorf("%s: compares at costs %v, want exactly one at %d", tc.name, costs, cost)
		}
	}
}
