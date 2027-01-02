package api

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// How many invoices one pod fetches from providers and wallets at once. Each
// can take many seconds, and anybody may ask for one.
const (
	maxForwardings           = 64
	maxForwardingsPerAddress = 4
	// Of those 4, for one caller: a stranger must not hold every place of a
	// person whose wallet is slow.
	maxForwardingsPerCaller = 2
)

const tooManyForwardings = "Too many payments to this address right now. Please try again in a moment."

// slots counts what is under way, in all and per address and caller. The zero
// value is ready.
type slots struct {
	mu  sync.Mutex
	all int
	per map[string]int
}

// take reports whether caller may start one more for address; if so, call done
// after it.
func (s *slots) take(address, caller string) (done func(), ok bool) {
	both := address + " " + caller
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all >= maxForwardings || s.per[address] >= maxForwardingsPerAddress || s.per[both] >= maxForwardingsPerCaller {
		return nil, false
	}
	if s.per == nil {
		s.per = map[string]int{}
	}
	s.all++
	s.per[address]++
	s.per[both]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.all--
		for _, key := range []string{address, both} {
			if s.per[key]--; s.per[key] == 0 {
				delete(s.per, key)
			}
		}
	}, true
}

var invoiceAmount = regexp.MustCompile(`^lnbc([1-9][0-9]*)([munp]?)$`)

// invoiceMsats returns the amount a BOLT11 invoice asks for, in millisatoshis.
// ok is false for anything but a mainnet invoice with an exact amount.
func invoiceMsats(pr string) (msats int64, ok bool) {
	pr = strings.ToLower(pr)
	m := invoiceAmount.FindStringSubmatch(pr[:max(strings.LastIndexByte(pr, '1'), 0)])
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, false
	}
	if m[2] == "p" { // a tenth of a millisatoshi
		return n / 10, n%10 == 0
	}
	unit := map[string]int64{"": 1e11, "m": 1e8, "u": 1e5, "n": 100}[m[2]]
	if n > math.MaxInt64/unit {
		return 0, false
	}
	return n * unit, true
}
