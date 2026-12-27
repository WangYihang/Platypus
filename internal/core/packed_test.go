package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

func unpack(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// In an upgrade of all hosts the agent is compressed once, not for each.
func TestPackedAgentsCompressOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		agent := bytes.Repeat([]byte("an agent "), 50_000)
		sum := sha256.Sum256(agent)
		id := hex.EncodeToString(sum[:])
		var p packedAgents
		opened := 0
		var fails error
		body := agent
		get := func() []byte {
			got := p.get(t.Context(), id, func(context.Context) (io.ReadCloser, error) {
				opened++
				return io.NopCloser(bytes.NewReader(body)), fails
			})
			synctest.Wait()
			return got
		}
		if get() != nil || opened != 0 {
			t.Fatalf("one download alone made it read %d times", opened)
		}
		fails = errors.New("the store is away")
		if get() != nil || opened != 1 {
			t.Fatalf("read %d times by the second download, want 1", opened)
		}
		fails, body = nil, []byte("another file")
		if get(); get() != nil {
			t.Fatal("it kept a file with another SHA-256")
		}
		body = agent
		get()
		before := opened
		for range 100 {
			if !bytes.Equal(unpack(t, get()), agent) {
				t.Fatal("not the agent")
			}
		}
		if opened != before {
			t.Errorf("read %d times more", opened-before)
		}
		time.Sleep(packedFor + time.Second)
		synctest.Wait()
		if inMemory(&p) != 0 {
			t.Error("still in memory after nobody asked for it")
		}
	})
}

func inMemory(p *packedAgents) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.byID)
}

// Somebody who asks for many platforms does not fill the memory.
func TestPackedAgentsAreFew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var p packedAgents
		for i := range 10 {
			agent := []byte{byte(i)}
			sum := sha256.Sum256(agent)
			for range 3 {
				p.get(t.Context(), hex.EncodeToString(sum[:]), func(context.Context) (io.ReadCloser, error) {
					return io.NopCloser(bytes.NewReader(agent)), nil
				})
				synctest.Wait()
			}
			time.Sleep(time.Second)
		}
		if n := inMemory(&p); n != packedMost {
			t.Errorf("%d in memory, want %d", n, packedMost)
		}
		time.Sleep(packedFor)
	})
}
