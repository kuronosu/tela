package iphone

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

const (
	testUDID = "00008130-000A1B2C3D4E5F60"
	testApp  = "com.example.app"
)

// fakeFile is a file of the fake phone. One that is open stays the same after
// its name goes to another.
type fakeFile struct {
	data     []byte
	birth    time.Time // zero: the phone does not tell it
	modified time.Time
}

// fakePhone is a usbmuxd with a phone behind it. The fields are read and
// written with mu.
type fakePhone struct {
	t  *testing.T
	mu sync.Mutex

	devices []any
	record  []byte            // the pair record; nil: none
	refuse  map[string]string // the errors of lockdownd, by request
	apps    dict              // the answer of Lookup
	files   map[string]*fakeFile
	install func(l *link) // answers to Upgrade; nil: nothing is said
	staged  []byte        // the .ipa that Upgrade found
	opened  map[string]int
	conns   []net.Conn

	phoneKeys tls.Certificate
	hostPEM   []byte
}

var fakeServices = []string{"com.apple.afc", "com.apple.mobile.installation_proxy", "com.apple.mobile.house_arrest", "com.apple.misagent"}

func usbDevice(id int, udid, kind string) dict {
	return dict{"MessageType": "Attached", "DeviceID": id, "Properties": dict{"DeviceID": id, "SerialNumber": udid, "ConnectionType": kind}}
}

func newKeys(t *testing.T, name string) (certificate, key []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})
}

// newFake starts a fake phone and points the package to it.
func newFake(t *testing.T) *fakePhone {
	t.Helper()
	f := &fakePhone{
		t:       t,
		devices: []any{usbDevice(7, strings.ReplaceAll(testUDID, "-", ""), "USB")},
		refuse:  map[string]string{},
		apps:    dict{testApp: dict{"CFBundleIdentifier": testApp, "UIFileSharingEnabled": true}},
		files:   map[string]*fakeFile{},
		opened:  map[string]int{},
	}
	hostCertificate, hostKey := newKeys(t, "host")
	phoneCertificate, phoneKey := newKeys(t, "phone")
	var err error
	if f.phoneKeys, err = tls.X509KeyPair(phoneCertificate, phoneKey); err != nil {
		t.Fatal(err)
	}
	f.hostPEM = hostCertificate
	if f.record, err = plist.Marshal(dict{"HostID": "HOST", "SystemBUID": "BUID", "HostCertificate": hostCertificate, "HostPrivateKey": hostKey}); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("USBMUXD_SOCKET_ADDRESS", ln.Addr().String())
	var running sync.WaitGroup
	running.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns = append(f.conns, conn)
			f.mu.Unlock()
			running.Go(func() {
				defer conn.Close()
				f.mux(conn)
			})
		}
	})
	t.Cleanup(func() {
		ln.Close()
		f.hangUp()
		running.Wait()
	})
	return f
}

// hangUp ends all connections, as an unplugged phone does.
func (f *fakePhone) hangUp() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		c.Close()
	}
	f.conns = nil
}

func (f *fakePhone) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// mux is usbmuxd's side of a connection.
func (f *fakePhone) mux(conn net.Conn) {
	for {
		var head [16]byte
		if _, err := io.ReadFull(conn, head[:]); err != nil {
			return
		}
		body := make([]byte, binary.LittleEndian.Uint32(head[:])-16)
		if _, err := io.ReadFull(conn, body); err != nil {
			return
		}
		request, err := plist.UnmarshalDict(body)
		if err != nil {
			f.t.Error(err)
			return
		}
		answer := dict{"MessageType": "Result", "Number": 0}
		port := uint16(0)
		f.mu.Lock()
		switch request["MessageType"] {
		case "ListDevices":
			answer = dict{"DeviceList": f.devices}
		case "ReadPairRecord":
			if f.record == nil || request["PairRecordID"] != testUDID {
				answer["Number"] = 2
			} else {
				answer = dict{"PairRecordData": f.record}
			}
		case "ReadBUID":
			answer = dict{"BUID": "BUID"}
		case "Connect":
			n, _ := integer(request["PortNumber"])
			port = uint16(n)<<8 | uint16(n)>>8
			if len(f.devices) == 0 {
				answer["Number"] = 2
				port = 0
			}
		default:
			f.t.Errorf("usbmuxd was asked %v", request["MessageType"])
		}
		f.mu.Unlock()
		b, err := plist.Marshal(answer)
		if err != nil {
			f.t.Error(err)
			return
		}
		out := binary.LittleEndian.AppendUint32(nil, uint32(16+len(b)))
		out = append(out, head[4:]...)
		if _, err := conn.Write(append(out, b...)); err != nil {
			return
		}
		if port != 0 {
			l := &link{conn: conn}
			if port == lockdownPort {
				f.lockdown(l)
			} else {
				f.service(l, fakeServices[port-1000])
			}
			return
		}
	}
}

// secure is the phone's side of TLS: it wants the certificate of the host.
func (f *fakePhone) secure(l *link) bool {
	others := x509.NewCertPool()
	others.AddCert(f.phoneKeys.Leaf)
	conn := tls.Server(l.conn, &tls.Config{Certificates: []tls.Certificate{f.phoneKeys}, ClientAuth: tls.RequireAnyClientCert, ClientCAs: others})
	if conn.Handshake() != nil {
		return false
	}
	block, _ := pem.Decode(f.hostPEM)
	if string(conn.ConnectionState().PeerCertificates[0].Raw) != string(block.Bytes) {
		f.t.Error("the phone got a certificate that is not the host's")
		return false
	}
	l.conn = conn
	return true
}

func (f *fakePhone) lockdown(l *link) {
	session := false
	for {
		request, err := l.receive()
		if err != nil {
			return
		}
		name := text(request["Request"])
		answer := dict{"Request": name}
		f.mu.Lock()
		refusal := f.refuse[name]
		f.mu.Unlock()
		secure := false
		switch {
		case refusal != "":
			answer["Error"] = refusal
		case name == "QueryType":
			answer["Type"] = "com.apple.mobile.lockdown"
		case name == "GetValue":
			answer["Value"] = map[string]string{"DeviceName": "Ana's iPhone", "ProductType": "iPhone16,1", "ProductVersion": "18.2"}[text(request["Key"])]
		case name == "StartSession":
			if request["HostID"] != "HOST" || request["SystemBUID"] != "BUID" {
				answer["Error"] = "InvalidHostID"
				break
			}
			answer["SessionID"], answer["EnableSessionSSL"] = "SESSION", true
			secure = true
		case name == "StartService" && session:
			for i, s := range fakeServices {
				if s == request["Service"] {
					answer["Port"] = 1000 + i
					answer["EnableServiceSSL"] = s != "com.apple.misagent"
				}
			}
		default:
			answer["Error"] = "SessionInactive"
		}
		if l.send(answer) != nil {
			return
		}
		if secure {
			if !f.secure(l) {
				return
			}
			session = true
		}
	}
}

func (f *fakePhone) service(l *link, name string) {
	f.set(func() { f.opened[name]++ })
	if name != "com.apple.misagent" && !f.secure(l) {
		return
	}
	if name == "com.apple.afc" {
		f.afc(l, "")
		return
	}
	request, err := l.receive()
	if err != nil {
		return
	}
	switch command := request["Command"]; {
	case name == "com.apple.misagent" && request["MessageType"] == "CopyAll":
		_ = l.send(dict{"Status": 0, "Payload": []any{[]byte("one"), []byte("two")}})
	case command == "VendDocuments":
		app, _ := f.apps[text(request["Identifier"])].(dict)
		if app["UIFileSharingEnabled"] != true {
			_ = l.send(dict{"Error": "InstallationLookupFailed"})
			return
		}
		if l.send(dict{"Status": "Complete"}) == nil {
			f.afc(l, "/Documents/")
		}
	case command == "Lookup":
		_ = l.send(dict{"Status": "Complete", "LookupResult": f.apps})
	case command == "Upgrade":
		f.mu.Lock()
		if file := f.files[text(request["PackagePath"])]; file != nil {
			f.staged = file.data
		}
		install := f.install
		f.mu.Unlock()
		if install != nil {
			install(l)
			return
		}
		_, _ = l.receive() // until the other side hangs up
	default:
		f.t.Errorf("%s was asked %v", name, request)
	}
}

// afc serves the files whose path starts with root.
func (f *fakePhone) afc(l *link, root string) {
	type open struct {
		file *fakeFile
		at   uint64
	}
	handles := map[uint64]*open{}
	for {
		var head [afcHeader]byte
		if _, err := io.ReadFull(l.conn, head[:]); err != nil {
			return
		}
		all, this := binary.LittleEndian.Uint64(head[8:]), binary.LittleEndian.Uint64(head[16:])
		body := make([]byte, all-afcHeader)
		if _, err := io.ReadFull(l.conn, body); err != nil {
			return
		}
		takes, payload := body[:this-afcHeader], body[this-afcHeader:]
		word := func(i int) uint64 { return binary.LittleEndian.Uint64(takes[8*i:]) }
		op := afcOperation(binary.LittleEndian.Uint64(head[32:]))
		answerOp, answer := afcStatus, words(0)
		fail := func(e afcError) { answer = words(uint64(e)) }
		f.mu.Lock()
		switch op {
		case afcFileInfo:
			path := strings.TrimSuffix(string(takes), "\x00")
			file := f.files[path]
			if file == nil || !strings.HasPrefix(path, root) {
				fail(afcNotFound)
				break
			}
			fields := []string{"st_size", strconv.Itoa(len(file.data)), "st_ifmt", "S_IFREG", "st_mtime", strconv.FormatInt(file.modified.UnixNano(), 10)}
			if !file.birth.IsZero() {
				fields = append(fields, "st_birthtime", strconv.FormatInt(file.birth.UnixNano(), 10))
			}
			answerOp, answer = afcData, []byte(strings.Join(fields, "\x00")+"\x00")
		case afcMakeDir:
			f.files[strings.TrimSuffix(string(takes), "\x00")] = &fakeFile{}
		case afcRemove:
			delete(f.files, strings.TrimSuffix(string(takes), "\x00"))
		case afcOpen:
			path := strings.TrimSuffix(string(takes[8:]), "\x00")
			if word(0) == afcWriteOnly {
				f.files[path] = &fakeFile{}
			}
			if f.files[path] == nil {
				fail(afcNotFound)
				break
			}
			handle := uint64(len(handles) + 1)
			handles[handle] = &open{file: f.files[path]}
			answerOp, answer = afcOpenResult, words(handle)
		case afcWrite:
			h := handles[word(0)]
			h.file.data = append(h.file.data, payload...)
		case afcSeek:
			handles[word(0)].at = word(2)
		case afcRead:
			h := handles[word(0)]
			from := min(h.at, uint64(len(h.file.data)))
			h.at = min(from+word(1), uint64(len(h.file.data)))
			answerOp, answer = afcData, h.file.data[from:h.at:h.at]
		case afcClose:
		default:
			fail(1)
		}
		f.mu.Unlock()
		out := append([]byte(afcMagic), words(uint64(afcHeader+len(answer)), uint64(afcHeader+len(answer)), binary.LittleEndian.Uint64(head[24:]), uint64(answerOp))...)
		if _, err := l.conn.Write(append(out, answer...)); err != nil {
			return
		}
	}
}

// shorten sets one of the waits for a test.
func shorten(t *testing.T, wait *time.Duration, to time.Duration) {
	before := *wait
	*wait = to
	t.Cleanup(func() { *wait = before })
}
