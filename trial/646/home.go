package main

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"time"
)

// home is the test for real networks: a few tries, then the speed of both
// ways, in plain words. It prints no address.
func home(o options) error {
	quiet = true
	c, err := dialRelay(o)
	if err != nil {
		return err
	}
	_ = c.Close()
	fmt.Printf("This computer: %s. Trying %d times for a direct connection.\n", runtime.GOOS, o.tries)
	var took []time.Duration
	ways, natMine, natHost := map[string]int{}, "", ""
	var last error
	for range o.tries {
		l, mine, host, err := connect(o)
		if mine != "" {
			natMine = mine
		}
		if host != "" {
			natHost = host
		}
		if errors.Is(err, errSecret) {
			return err
		}
		if err != nil {
			last = err
			continue
		}
		took = append(took, l.took)
		ways[l.to]++
		l.close()
		time.Sleep(300 * time.Millisecond)
	}
	words := map[string]string{"easy": "keeps one port (easy)", "hard": "changes its port for each target (hard)", "none": "UDP to the relay gets no answer", "": "not known"}
	fmt.Printf("NAT of this computer: %s\nNAT of the host:      %s\n", words[natMine], words[natHost])
	fmt.Printf("Direct: %d of %d\n", len(took), o.tries)
	for way, n := range ways {
		fmt.Printf("  over %s: %d\n", way, n)
	}
	if len(took) > 0 {
		slices.Sort(took)
		fmt.Printf("  ready after %d ms (median), %d ms at most\n", took[len(took)/2].Milliseconds(), took[len(took)-1].Milliseconds())
	} else if last != nil {
		fmt.Printf("  the last try: %v\n", last)
	}

	return nil
}
