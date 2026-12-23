package main

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"

	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/vpn"
)

// networks reads --vpn.
func (c *forwardCmd) networks() ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range c.VPN {
		n, err := vpn.ParseNetwork(s)
		if err != nil {
			return nil, fmt.Errorf("--vpn: %w", err)
		}
		out = append(out, n)
	}
	return out, nil
}

// use takes over a new card, and gives up the rights that it needed.
func (f *forwarder) use(card *vpn.Card) error {
	if err := vpn.DropRights(); err != nil {
		return fmt.Errorf("root cannot be given up: %w", err)
	}
	f.card = card
	for _, n := range card.Networks() {
		f.api.bind = append(f.api.bind, "vpn "+n.String())
	}
	f.api.http = dialWith(f.api.http, card)
	return nil
}

// dialWith returns c, but connecting beside the card.
func dialWith(c *http.Client, card *vpn.Card) *http.Client {
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		tr = http.DefaultTransport.(*http.Transport)
	}
	tr = tr.Clone()
	tr.DialContext = card.DialContext
	return &http.Client{Transport: tr, CheckRedirect: c.CheckRedirect}
}

// cardLost is a card that somebody removed.
type cardLost struct{ error }

// cardError is why ctx ended: nil, unless the card was lost.
func cardError(ctx context.Context) error {
	if lost, ok := context.Cause(ctx).(cardLost); ok {
		return lost.error
	}
	return nil
}

func (f *forwarder) acceptCard(ctx context.Context, fail context.CancelCauseFunc) {
	for {
		r, err := f.card.Accept(ctx)
		if err != nil {
			fail(cardLost{err}) // no effect if ctx has ended
			return
		}
		f.conns.Go(func() { f.carryCard(ctx, r) })
	}
}

// carryCard connects one program to its target. The program waits for the
// answer of the host, so that a refusal looks like one.
func (f *forwarder) carryCard(ctx context.Context, r *vpn.Request) {
	to := r.Target()
	conn, err := f.connect(ctx, to.Addr().String(), to.Port())
	if err != nil {
		f.refused(to.String(), err)
		r.Refuse()
		return
	}
	c, err := r.Accept()
	if err != nil {
		conn.Abort()
		return
	}
	_, _, _ = forward.Relay(ctx, c, conn)
}
