package android

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"
)

const typeA = 1

// dnsReply answers a query of one question with rcode and an address each.
func dnsReply(query []byte, rcode byte, addrs ...netip.Addr) []byte {
	end := 12
	for query[end] != 0 {
		end += 1 + int(query[end])
	}
	end += 5 // the root, the type and the class
	r := slices.Clone(query[:end])
	r[2], r[3] = r[2]|0x80, 0x80|rcode
	binary.BigEndian.PutUint16(r[6:], uint16(len(addrs)))
	clear(r[8:12])
	for _, a := range addrs {
		b := a.AsSlice()
		r = append(r, 0xc0, 12)            // the name of the question
		r = append(r, query[end-4:end]...) // its type and class
		r = binary.BigEndian.AppendUint32(r, 60)
		r = binary.BigEndian.AppendUint16(r, uint16(len(b)))
		r = append(r, b...)
	}
	return r
}

func resolver(ask func(query []byte, until time.Time) ([]byte, error)) *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return &dnsConn{ask: ask}, nil
	}}
}

func TestDNS(t *testing.T) {
	want := []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")}
	for i := range 90 { // an answer that no UDP packet would carry
		want = append(want, netip.AddrFrom4([4]byte{198, 51, 100, byte(i)}))
	}
	r := resolver(func(q []byte, until time.Time) ([]byte, error) {
		if d := time.Until(until); d <= 0 || d > time.Minute {
			t.Errorf("the query may take %v", d)
		}
		end := slices.Index(q[12:], 0) + 12
		if binary.BigEndian.Uint16(q[end+1:]) != typeA {
			return dnsReply(q, 0), nil
		}
		return dnsReply(q, 0, want...), nil
	})
	got, err := r.LookupNetIP(t.Context(), "ip", "phone.example.com.")
	if err != nil {
		t.Fatal(err)
	}
	sort := func(a []netip.Addr) []netip.Addr { slices.SortFunc(a, netip.Addr.Compare); return a }
	for i := range got {
		got[i] = got[i].Unmap()
	}
	if !slices.Equal(sort(got), sort(want)) {
		t.Errorf("got %v", got)
	}
}

func TestDNSErrors(t *testing.T) {
	var e *net.DNSError
	_, err := resolver(func(q []byte, _ time.Time) ([]byte, error) { return dnsReply(q, 3), nil }).
		LookupHost(t.Context(), "nobody.example.com.")
	if !errors.As(err, &e) || !e.IsNotFound {
		t.Errorf("a name that does not exist: %v", err)
	}
	_, err = resolver(func([]byte, time.Time) ([]byte, error) { return nil, os.ErrDeadlineExceeded }).
		LookupHost(t.Context(), "slow.example.com.")
	if !errors.As(err, &e) || !e.IsTimeout {
		t.Errorf("no answer in time: %v", err)
	}
	_, err = resolver(func([]byte, time.Time) ([]byte, error) { return nil, syscall.ENETDOWN }).
		LookupHost(t.Context(), "offline.example.com.")
	if !errors.As(err, &e) || e.IsNotFound {
		t.Errorf("without a network: %v", err)
	}
}
