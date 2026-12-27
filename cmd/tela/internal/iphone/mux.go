package iphone

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strings"

	"github.com/kuronosu/tela/internal/plist"
)

// usbmuxd's protocol: a header of four little-endian words (the length with
// it, the version, the type of message and a number that the answer repeats)
// and an XML property list. After a Connect that went well, the connection is
// one to the port of the phone.

const (
	muxHeader  = 16
	muxVersion = 1 // the one with property lists
	muxPlist   = 8 // the type of those messages
)

// The results of usbmuxd that mean something here.
const (
	muxNoRecord  = 2 // ENOENT, to ReadPairRecord
	muxBadDevice = 2 // to Connect
	muxRefused   = 3
)

// muxAddress is where usbmuxd listens. USBMUXD_SOCKET_ADDRESS is
// libimobiledevice's variable: UNIX:path or host:port.
func muxAddress() (network, address string, err error) {
	if env := os.Getenv("USBMUXD_SOCKET_ADDRESS"); env != "" {
		if path, ok := strings.CutPrefix(env, "UNIX:"); ok && path != "" {
			return "unix", path, nil
		}
		if _, port, err := net.SplitHostPort(env); err != nil || port == "" {
			return "", "", fmt.Errorf("USBMUXD_SOCKET_ADDRESS is %q: set it to UNIX:path or host:port, or unset it", env)
		}
		return "tcp", env, nil
	}
	if runtime.GOOS == "windows" {
		return "tcp", "127.0.0.1:27015", nil
	}
	return "unix", "/var/run/usbmuxd", nil
}

// noMux explains that usbmuxd does not answer. On Linux its udev rules start
// it with the first phone and end it with the last, so there may just be none.
func noMux(goos string, err error) error {
	switch goos {
	case "windows":
		return fmt.Errorf("the driver for the iPhone, which is Apple's, is not running (%w): install Apple Devices or iTunes from the Microsoft Store, open it once with the iPhone connected, and try again", err)
	case "darwin":
		return fmt.Errorf("the usbmuxd service of macOS does not answer (%w): connect the iPhone again, or restart the computer", err)
	}
	return fmt.Errorf("usbmuxd, which talks to the iPhone, is not running (%w): connect the iPhone by cable, which usually starts it; if that does not, install it (Debian and Ubuntu: apt install usbmuxd; Arch: pacman -S usbmuxd; Fedora: dnf install usbmuxd) and start it with systemctl start usbmuxd", err)
}

func dialMux(ctx context.Context) (*link, error) {
	network, address, err := muxAddress()
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: answerWait}
	conn, err := d.DialContext(ctx, network, address)
	if err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return nil, noMux(runtime.GOOS, err)
	}
	return &link{conn: conn}, nil
}

// askMux sends a request to usbmuxd and returns its answer.
func (l *link) askMux(ctx context.Context, kind string, more dict) (answer dict, err error) {
	message := dict{
		"MessageType":         kind,
		"ClientVersionString": "tela",
		"ProgName":            "tela",
		"kLibUSBMuxVersion":   3,
	}
	for k, v := range more {
		message[k] = v
	}
	body, err := plist.Marshal(message)
	if err != nil {
		return nil, err
	}
	const tag = 1 // one request at a time
	head := make([]byte, 0, muxHeader+len(body))
	for _, word := range []int{muxHeader + len(body), muxVersion, muxPlist, tag} {
		head = binary.LittleEndian.AppendUint32(head, uint32(word))
	}
	err = l.within(ctx, answerWait, func() error {
		if _, err := l.conn.Write(append(head, body...)); err != nil {
			return err
		}
		var head [muxHeader]byte
		if _, err := io.ReadFull(l.conn, head[:]); err != nil {
			return err
		}
		n := binary.LittleEndian.Uint32(head[:])
		if n < muxHeader || n > maxMessage || binary.LittleEndian.Uint32(head[8:]) != muxPlist {
			return errors.New("usbmuxd answered something else than expected: is it another program at its address?")
		}
		b := make([]byte, n-muxHeader)
		if _, err := io.ReadFull(l.conn, b); err != nil {
			return err
		}
		answer, err = decodeDict(b)
		return err
	})
	var silent silentError
	switch {
	case errors.As(err, &silent):
		return nil, noMux(runtime.GOOS, fmt.Errorf("no answer in %v", silent.waited))
	case errors.Is(err, errGone):
		return nil, noMux(runtime.GOOS, errors.New("it ended the connection"))
	}
	return answer, err
}

// askMux asks usbmuxd something on a connection of its own.
func askMux(ctx context.Context, kind string, more dict) (dict, error) {
	l, err := dialMux(ctx)
	if err != nil {
		return nil, err
	}
	defer l.close()
	return l.askMux(ctx, kind, more)
}

// device is a phone as usbmuxd knows it.
type device struct {
	id   int64 // usbmuxd's number, another each time it is connected
	udid string
}

// normalUDID is the form in which usbmuxd names pair records: the newer IDs,
// of 24 digits, have a hyphen, which USB does not give.
func normalUDID(udid string) string {
	if len(udid) == 24 {
		return udid[:8] + "-" + udid[8:]
	}
	return udid
}

// listDevices lists the phones connected by cable.
func listDevices(ctx context.Context) ([]device, error) {
	answer, err := askMux(ctx, "ListDevices", nil)
	if err != nil {
		return nil, err
	}
	list, ok := answer["DeviceList"].([]any)
	if !ok {
		return nil, fmt.Errorf("usbmuxd did not list the phones (result %v): start it again and try again", answer["Number"])
	}
	var devices []device
	for _, v := range list {
		entry, _ := v.(dict)
		properties, _ := entry["Properties"].(dict)
		id, ok := integer(properties["DeviceID"])
		udid := text(properties["SerialNumber"])
		if !ok || udid == "" || text(properties["ConnectionType"]) != "USB" {
			continue
		}
		devices = append(devices, device{id, normalUDID(udid)})
	}
	return devices, nil
}

// connect opens a connection to a port of the phone.
func (d device) connect(ctx context.Context, port uint16) (*link, error) {
	l, err := dialMux(ctx)
	if err != nil {
		return nil, err
	}
	// The port goes in network order, inside a number.
	swapped := port<<8 | port>>8
	answer, err := l.askMux(ctx, "Connect", dict{"DeviceID": d.id, "PortNumber": swapped})
	if err != nil {
		l.close()
		return nil, err
	}
	switch result, ok := integer(answer["Number"]); {
	case ok && result == 0:
		return l, nil
	case result == muxBadDevice:
		err = errGone
	case result == muxRefused:
		err = errors.New("the phone refused the connection: unlock it, connect the cable again, and try again")
	default:
		err = fmt.Errorf("usbmuxd could not connect to the phone (result %v): connect the cable again and try again", answer["Number"])
	}
	l.close()
	return nil, err
}

// pairRecord is what the phone and this computer agreed on when the user
// tapped Trust. Its keys are secret.
type pairRecord struct {
	hostID, systemBUID string
	certificate, key   []byte // PEM
}

// readPairRecord gets the pair record that usbmuxd keeps for the phone.
func (d device) readPairRecord(ctx context.Context) (pairRecord, error) {
	answer, err := askMux(ctx, "ReadPairRecord", dict{"PairRecordID": d.udid})
	if err != nil {
		return pairRecord{}, err
	}
	data, ok := answer["PairRecordData"].([]byte)
	if !ok {
		if n, _ := integer(answer["Number"]); n != muxNoRecord {
			return pairRecord{}, fmt.Errorf("usbmuxd did not give the keys for the phone (result %v): %w", answer["Number"], errUntrusted)
		}
		return pairRecord{}, errUntrusted
	}
	record, err := decodeDict(data)
	if err != nil {
		return pairRecord{}, errUntrusted
	}
	r := pairRecord{hostID: text(record["HostID"]), systemBUID: text(record["SystemBUID"])}
	r.certificate, _ = record["HostCertificate"].([]byte)
	r.key, _ = record["HostPrivateKey"].([]byte)
	if r.hostID == "" || len(r.certificate) == 0 || len(r.key) == 0 {
		return pairRecord{}, errUntrusted
	}
	if r.systemBUID == "" {
		// An older record; usbmuxd has it as well.
		answer, err := askMux(ctx, "ReadBUID", nil)
		if err != nil {
			return pairRecord{}, err
		}
		r.systemBUID = text(answer["BUID"])
	}
	return r, nil
}
