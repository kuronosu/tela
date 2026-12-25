package ipa

import (
	"crypto/x509"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

// Profile is a provisioning profile, a .mobileprovision file: Apple's word
// that apps of an ID, signed with some certificates, run on some devices.
type Profile struct {
	Name         string
	TeamID       string
	AppID        string // the bundle ID it is for, which may end in "*"
	Expires      time.Time
	Devices      []string // UDIDs
	AllDevices   bool     // of an organization, instead of Devices
	Certificates []*x509.Certificate
	Entitlements plist.Dict
	Raw          []byte // the file
}

// ReadProfile reads a .mobileprovision. It does not check Apple's signature
// of it, which the phone does.
func ReadProfile(data []byte) (*Profile, error) {
	content, err := cmsContent(data)
	if err != nil {
		return nil, fmt.Errorf("ipa: this is not a provisioning profile, the .mobileprovision file that Xcode or Apple's developer site gives: %w", err)
	}
	d, err := plist.UnmarshalDict(content)
	if err != nil {
		return nil, fmt.Errorf("ipa: the provisioning profile cannot be read: %w", err)
	}
	p := &Profile{Raw: data}
	p.Name, _ = d["Name"].(string)
	p.Expires, _ = d["ExpirationDate"].(time.Time)
	p.AllDevices, _ = d["ProvisionsAllDevices"].(bool)
	p.Devices = texts(d["ProvisionedDevices"])
	p.Entitlements, _ = d["Entitlements"].(plist.Dict)
	if systems := texts(d["Platform"]); len(systems) > 0 && !slices.Contains(systems, "iOS") {
		return nil, fmt.Errorf("ipa: the profile %q is for %s; use one for iOS", p.Name, strings.Join(systems, " and "))
	}
	if teams := texts(d["TeamIdentifier"]); len(teams) > 0 {
		p.TeamID = teams[0]
	}
	// The prefix is usually the team, but not in old accounts.
	app, _ := p.Entitlements["application-identifier"].(string)
	_, p.AppID, _ = strings.Cut(app, ".")
	if p.AppID == "" || p.TeamID == "" || p.Expires.IsZero() {
		return nil, fmt.Errorf("ipa: the provisioning profile %q does not say its app ID, its team or when it expires", p.Name)
	}
	certs, _ := d["DeveloperCertificates"].(plist.Array)
	for _, c := range certs {
		der, _ := c.([]byte)
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("ipa: a certificate of the provisioning profile %q cannot be read: %w", p.Name, err)
		}
		p.Certificates = append(p.Certificates, cert)
	}
	if len(p.Certificates) == 0 {
		return nil, fmt.Errorf("ipa: the provisioning profile %q has no certificates", p.Name)
	}
	return p, nil
}

// texts returns the strings of an array.
func texts(v any) []string {
	var out []string
	list, _ := v.(plist.Array)
	for _, e := range list {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// Covers reports whether an app with that ID can be signed with the profile.
func (p *Profile) Covers(bundleID string) bool {
	if prefix, ok := strings.CutSuffix(p.AppID, "*"); ok {
		return len(bundleID) > len(prefix) && strings.HasPrefix(bundleID, prefix)
	}
	return bundleID == p.AppID
}

// check returns why the profile is no good for the app at that time.
func (p *Profile) check(bundleID string, now time.Time) error {
	if !now.Before(p.Expires) {
		return fmt.Errorf("ipa: the provisioning profile %q expired on %s; get a new one from Xcode or Apple's developer site", p.Name, day(p.Expires))
	}
	if p.Covers(bundleID) {
		return nil
	}
	if prefix, ok := strings.CutSuffix(p.AppID, "*"); ok {
		return fmt.Errorf("ipa: the provisioning profile %q is for the app IDs %s, and the app is %s; build it with an ID of those, such as -id %sapp, or use another profile", p.Name, p.AppID, bundleID, prefix)
	}
	return fmt.Errorf("ipa: the provisioning profile %q is for the app ID %s, and the app is %s; build it with -id %s, or use another profile", p.Name, p.AppID, bundleID, p.AppID)
}

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

// entitlements returns what the app is signed to do: all that the profile
// allows, with the app's own ID where the profile has a wildcard.
func (p *Profile) entitlements(bundleID string) (plist.Dict, error) {
	out := plist.Dict{}
	for k, v := range p.Entitlements {
		if v := own(v, bundleID); v != nil {
			out[k] = v
		}
	}
	id, _ := out["application-identifier"].(string)
	if !strings.HasSuffix(id, "."+bundleID) {
		return nil, errors.New("ipa: the provisioning profile has a wrong application-identifier")
	}
	return out, nil
}

// own replaces the wildcards of an entitlement: "TEAM.*" is "TEAM." and the
// app's ID. It is nil when there is nothing of the app in it: a lone "*"
// lets the app ask for any value, and it asks for none.
func own(v any, bundleID string) any {
	switch v := v.(type) {
	case string:
		pattern, ok := strings.CutSuffix(v, "*")
		if !ok {
			return v
		}
		head, _, _ := strings.Cut(pattern, ".")
		if s := head + "." + bundleID; head != "" && strings.HasPrefix(s, pattern) {
			return s
		}
		return nil
	case plist.Array:
		out := plist.Array{}
		for _, e := range v {
			if e := own(e, bundleID); e != nil {
				out = append(out, e)
			}
		}
		if len(out) == 0 && len(v) != 0 {
			return nil
		}
		return out
	}
	return v
}
