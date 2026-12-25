package route

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/patrickmn/go-cache"
)

func TestResolverReleasesCoordinationEntry(t *testing.T) {
	failing := failingNetResolver()
	resolver := &resolver{
		remoteUDPResolver: failing,
		remoteTCPResolver: failing,
		secondaryResolver: failing,
		dnsCache:          cache.New(time.Minute, 0),
		useRemoteDNS:      true,
	}

	_, _ = resolver.resolve(context.Background(), "missing.example")
	resolver.resolutionMu.Lock()
	defer resolver.resolutionMu.Unlock()
	if entries := len(resolver.resolutions); entries != 0 {
		t.Fatalf("coordination entries after Resolve = %d, want 0", entries)
	}
}

func TestResolverRotatesConfiguredDNSAddresses(t *testing.T) {
	first := net.ParseIP("192.0.2.1")
	second := net.ParseIP("192.0.2.2")
	resolver := &resolver{
		dnsResource: map[string][]net.IP{"service.example": {first, second}},
		dnsCache:    cache.New(time.Minute, 0),
	}

	gotFirst, err := resolver.resolve(context.Background(), "service.example")
	if err != nil {
		t.Fatalf("first Resolve() error = %v", err)
	}
	gotSecond, err := resolver.resolve(context.Background(), "service.example")
	if err != nil {
		t.Fatalf("second Resolve() error = %v", err)
	}
	if !gotFirst.Equal(first) || !gotSecond.Equal(second) {
		t.Fatalf("rotated addresses = %s, %s, want %s, %s", gotFirst, gotSecond, first, second)
	}
}

func TestResolverWaitingCallerHonorsContext(t *testing.T) {
	started := make(chan struct{}, 1)
	blocking := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	resolver := &resolver{
		remoteUDPResolver: blocking,
		remoteTCPResolver: blocking,
		secondaryResolver: failingNetResolver(),
		dnsCache:          cache.New(time.Minute, 0),
		useRemoteDNS:      true,
	}

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()
	leaderDone := make(chan struct{})
	go func() {
		_, _ = resolver.resolve(leaderCtx, "blocked.example")
		close(leaderDone)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("leader DNS lookup did not start")
	}

	resolver.resolutionMu.Lock()
	call := resolver.resolutions["blocked.example"]
	resolver.resolutionMu.Unlock()
	if call == nil {
		t.Fatal("missing coordinated lookup")
	}
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	cancelWaiter()
	result := make(chan error, 1)
	go func() {
		_, err := resolver.resolve(waiterCtx, "blocked.example")
		result <- err
	}()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waiting Resolve error = %v, want context.Canceled", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("waiting Resolve did not stop after context cancellation")
	}

	cancelLeader()
	select {
	case <-leaderDone:
	case <-time.After(time.Second):
		t.Fatal("leader Resolve did not stop after context cancellation")
	}
	select {
	case <-call.done:
	case <-time.After(time.Second):
		t.Fatal("lookup continued after all callers canceled")
	}
	resolver.resolutionMu.Lock()
	defer resolver.resolutionMu.Unlock()
	if len(resolver.resolutions) != 0 {
		t.Fatal("canceled lookup retained")
	}
}

func TestResolverCloseCancelsAndRejectsLookups(t *testing.T) {
	r := &resolver{}
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := r.resolveCoordinated(t.Context(), "example", func(ctx context.Context) (net.IP, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		})
		done <- err
	}()
	<-started
	r.close()
	r.close()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("close did not stop lookup")
	}
	if _, err := r.resolveCoordinated(t.Context(), "example", nil); !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
}

func TestResolverLeaderCancellationDoesNotCancelWaiter(t *testing.T) {
	resolver := &resolver{}
	started := make(chan struct{})
	release := make(chan struct{})
	want := net.ParseIP("192.0.2.20")
	lookup := func(ctx context.Context) (net.IP, error) {
		close(started)
		select {
		case <-release:
			return want, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderResult := make(chan error, 1)
	go func() {
		_, err := resolver.resolveCoordinated(leaderCtx, "shared.example", lookup)
		leaderResult <- err
	}()
	<-started

	waiterResult := make(chan struct {
		ip  net.IP
		err error
	}, 1)
	unexpectedLookup := make(chan struct{}, 1)
	go func() {
		ip, err := resolver.resolveCoordinated(context.Background(), "shared.example", func(context.Context) (net.IP, error) {
			unexpectedLookup <- struct{}{}
			return nil, errors.New("waiter unexpectedly started a second lookup")
		})
		waiterResult <- struct {
			ip  net.IP
			err error
		}{ip: ip, err: err}
	}()
	deadline := time.Now().Add(time.Second)
	for {
		resolver.resolutionMu.Lock()
		waiters := resolver.resolutions["shared.example"].waiters
		resolver.resolutionMu.Unlock()
		if waiters == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("waiter did not join the shared lookup")
		}
		time.Sleep(time.Millisecond)
	}

	cancelLeader()
	if err := <-leaderResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("leader error = %v, want context.Canceled", err)
	}
	close(release)
	result := <-waiterResult
	if result.err != nil || !result.ip.Equal(want) {
		t.Fatalf("waiter result = %s, %v, want %s, nil", result.ip, result.err, want)
	}
	select {
	case <-unexpectedLookup:
		t.Fatal("waiter unexpectedly started a second lookup")
	default:
	}
}

func TestLookupIPWithTCPFallbackHedgesSlowUDP(t *testing.T) {
	want := net.ParseIP("192.0.2.10")
	udpCanceled := make(chan struct{})
	udp := func(ctx context.Context, _, _ string) ([]net.IP, error) {
		<-ctx.Done()
		close(udpCanceled)
		return nil, ctx.Err()
	}
	tcp := func(context.Context, string, string) ([]net.IP, error) {
		return []net.IP{want}, nil
	}

	started := time.Now()
	ips, udpFailed, err := lookupIPWithTCPFallback(context.Background(), "slow.example", udp, tcp, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("lookupIPWithTCPFallback() error = %v", err)
	}
	if udpFailed {
		t.Fatal("slow UDP was hedged, not proven failed")
	}
	if len(ips) != 1 || !ips[0].Equal(want) {
		t.Fatalf("lookup result = %v, want %s", ips, want)
	}
	if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
		t.Fatalf("hedged lookup took %s", elapsed)
	}
	select {
	case <-udpCanceled:
	case <-time.After(time.Second):
		t.Fatal("losing UDP lookup was not canceled")
	}
}

func TestLookupIPWithTCPFallbackKeepsFastUDP(t *testing.T) {
	want := net.ParseIP("192.0.2.11")
	tcpCalled := make(chan struct{}, 1)
	udp := func(context.Context, string, string) ([]net.IP, error) {
		return []net.IP{want}, nil
	}
	tcp := func(context.Context, string, string) ([]net.IP, error) {
		tcpCalled <- struct{}{}
		return nil, errors.New("unexpected TCP lookup")
	}

	ips, udpFailed, err := lookupIPWithTCPFallback(context.Background(), "fast.example", udp, tcp, time.Second)
	if err != nil || udpFailed || len(ips) != 1 || !ips[0].Equal(want) {
		t.Fatalf("lookup result = %v, udpFailed=%v, err=%v", ips, udpFailed, err)
	}
	select {
	case <-tcpCalled:
		t.Fatal("TCP lookup started for a fast UDP response")
	default:
	}
}

func TestLookupIPWithTCPFallbackMarksUDPFailure(t *testing.T) {
	want := net.ParseIP("192.0.2.12")
	udp := func(context.Context, string, string) ([]net.IP, error) {
		return nil, errors.New("UDP unavailable")
	}
	tcp := func(context.Context, string, string) ([]net.IP, error) {
		return []net.IP{want}, nil
	}

	ips, udpFailed, err := lookupIPWithTCPFallback(context.Background(), "failed.example", udp, tcp, time.Second)
	if err != nil || !udpFailed || len(ips) != 1 || !ips[0].Equal(want) {
		t.Fatalf("lookup result = %v, udpFailed=%v, err=%v", ips, udpFailed, err)
	}
}

func failingNetResolver() *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("DNS unavailable")
		},
	}
}
