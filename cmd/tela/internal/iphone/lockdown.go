package iphone

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
)

// lockdownPort is the port of the phone where lockdownd listens.
const lockdownPort = 62078

// errUntrusted is that the phone and this computer have not agreed to trust
// each other, or one of them forgot it.
var errUntrusted = errors.New("the phone does not trust this computer yet: unlock it, connect the cable again, and tap Trust when it asks")

// lockdownError is a refusal of lockdownd, under the name it gives it.
type lockdownError struct{ request, name string }

func (e lockdownError) Error() string {
	switch e.name {
	case "PasswordProtected", "PasscodeRequired":
		return "the phone is locked with its passcode: unlock it and try again"
	case "PairingDialogResponsePending":
		return "the phone is asking whether to trust this computer: unlock it, tap Trust, and try again"
	case "UserDeniedPairing":
		return "the phone was told not to trust this computer: connect the cable again and tap Trust (if it does not ask, reset it in Settings > General > Transfer or Reset iPhone > Reset > Reset Location & Privacy)"
	case "InvalidHostID", "MissingHostID", "InvalidPairRecord", "MissingPairRecord":
		return errUntrusted.Error()
	case "InvalidService":
		return "the phone does not offer a service that this needs: update its iOS"
	case "ServiceProhibited", "MCProtected":
		return fmt.Sprintf("a configuration profile of the phone does not allow this (%s): ask who manages the phone", e.name)
	}
	return fmt.Sprintf("the phone refused the request %s (%s): unlock it, connect the cable again, and try again", e.request, e.name)
}

// lockdown is a connection to lockdownd.
type lockdown struct {
	*link
	device device
	record pairRecord // after startSession
}

func openLockdown(ctx context.Context, d device) (*lockdown, error) {
	conn, err := d.connect(ctx, lockdownPort)
	if err != nil {
		return nil, err
	}
	l := &lockdown{link: conn, device: d}
	answer, err := l.request(ctx, "QueryType", nil)
	if err == nil && text(answer["Type"]) != "com.apple.mobile.lockdown" {
		err = errors.New("the phone is in recovery mode: finish its update or restart it, and try again")
	}
	if err != nil {
		l.close()
		return nil, err
	}
	return l, nil
}

func (l *lockdown) request(ctx context.Context, name string, more dict) (dict, error) {
	message := dict{"Label": "tela", "Request": name}
	for k, v := range more {
		message[k] = v
	}
	answer, err := l.ask(ctx, answerWait, message)
	if err != nil {
		return nil, err
	}
	if refusal, ok := answer["Error"]; ok {
		return nil, lockdownError{name, text(refusal)}
	}
	return answer, nil
}

// startSession makes the phone trust this connection.
func (l *lockdown) startSession(ctx context.Context) (err error) {
	if l.record, err = l.device.readPairRecord(ctx); err != nil {
		return err
	}
	answer, err := l.request(ctx, "StartSession", dict{"HostID": l.record.hostID, "SystemBUID": l.record.systemBUID})
	if err != nil {
		return err
	}
	if secure, _ := answer["EnableSessionSSL"].(bool); secure {
		return l.secure(ctx, l.record)
	}
	return nil
}

func errKeys(err error) error {
	return fmt.Errorf("the phone did not accept the keys of this computer (%v): unlock it, connect the cable again, and tap Trust if it asks", err)
}

// secure starts TLS on a connection.
func (l *link) secure(ctx context.Context, record pairRecord) error {
	certificate, err := tls.X509KeyPair(record.certificate, record.key)
	if err != nil {
		return errUntrusted // without err, which may tell of the key
	}
	config := &tls.Config{
		// The phone's certificate is of no authority: this computer made it
		// when they paired. The phone checks who connects, not the reverse;
		// libimobiledevice does the same.
		InsecureSkipVerify: true,
		// Not Certificates, which sends none if the phone names authorities
		// that did not issue it.
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return &certificate, nil
		},
	}
	return l.within(ctx, answerWait, func() error {
		conn := tls.Client(l.conn, config)
		if err := conn.Handshake(); err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return err
			}
			return errKeys(err) // the phone may just hang up
		}
		l.conn = conn
		return nil
	})
}

// describe fills in what the phone says of itself.
func (l *lockdown) describe(ctx context.Context, p *Phone) error {
	for key, to := range map[string]*string{"DeviceName": &p.Name, "ProductType": &p.Model, "ProductVersion": &p.Version} {
		answer, err := l.request(ctx, "GetValue", dict{"Key": key})
		if err != nil {
			return err
		}
		*to = text(answer["Value"])
	}
	return nil
}

// startService starts a service of the phone and connects to it.
func (l *lockdown) startService(ctx context.Context, name string) (*link, error) {
	answer, err := l.request(ctx, "StartService", dict{"Service": name})
	if err != nil {
		return nil, err
	}
	port, _ := integer(answer["Port"])
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("the phone gave no port for its service %s: restart the phone and try again", name)
	}
	service, err := l.device.connect(ctx, uint16(port))
	if err != nil {
		return nil, err
	}
	if secure, _ := answer["EnableServiceSSL"].(bool); secure {
		if err := service.secure(ctx, l.record); err != nil {
			service.close()
			return nil, err
		}
	}
	return service, nil
}
