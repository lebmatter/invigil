package core

import (
	"net/http"
	"runtime"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// hashWait is how long a password check waits for a free slot before the
// request is turned away as busy.
var hashWait = 10 * time.Second

// defaultPasswordChecks leaves half the CPUs to everything else, so a
// burst of sign-ins cannot starve candidates already in an exam.
func defaultPasswordChecks() int {
	return max(1, runtime.GOMAXPROCS(0)/2)
}

// errPasswordBusy is returned when every password slot stayed taken for
// hashWait. It is not a failed login.
var errPasswordBusy = Errorf(http.StatusServiceUnavailable,
	"Too many people are signing in at the moment. Please try again in a few seconds")

// IsPasswordBusy reports whether err means the password check was turned
// away for load, not that the password was wrong.
func IsPasswordBusy(err error) bool { return err == errPasswordBusy }

// withPasswordSlot runs f, a bcrypt hash or compare, holding one of the
// limited password slots.
func (c *Core) withPasswordSlot(f func()) error {
	t := time.NewTimer(hashWait)
	defer t.Stop()
	select {
	case c.passwordSlots <- struct{}{}:
	case <-t.C:
		return errPasswordBusy
	}
	defer func() { <-c.passwordSlots }()
	f()
	return nil
}

// passwordMatches reports whether password matches hash.
func (c *Core) passwordMatches(hash []byte, password string) (bool, error) {
	if c.onPasswordCompare != nil {
		cost, _ := bcrypt.Cost(hash)
		c.onPasswordCompare(cost)
	}
	var ok bool
	err := c.withPasswordSlot(func() {
		ok = bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
	})
	return ok, err
}

// dummyHash is what Authenticate compares against when there is no real
// hash to check, made once at the site's bcrypt cost so that the compare
// takes as long as a real one.
func (c *Core) dummyHash() []byte {
	c.dummyOnce.Do(func() {
		c.dummy, _ = bcrypt.GenerateFromPassword([]byte(NewToken()), c.bcryptCost())
	})
	return c.dummy
}

// bcryptCost is the cost new hashes are made at.
func (c *Core) bcryptCost() int {
	if c.opt.BcryptCost == 0 {
		return bcrypt.DefaultCost
	}
	return c.opt.BcryptCost
}

// hashPassword returns the bcrypt hash of password at the configured cost.
func (c *Core) hashPassword(password string) ([]byte, error) {
	cost := c.bcryptCost()
	var hash []byte
	var herr error
	if err := c.withPasswordSlot(func() {
		hash, herr = bcrypt.GenerateFromPassword([]byte(password), cost)
	}); err != nil {
		return nil, err
	}
	return hash, herr
}
