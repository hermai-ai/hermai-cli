package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/devices"
	"github.com/go-rod/rod/lib/proto"
	"github.com/go-rod/stealth"
)

// acceptLanguage is what a stock US Chrome sends.
const acceptLanguage = "en-US,en;q=0.9"

// UserAgentOverride makes every page of one browser report the engine that is
// really running, as a normal (non-headless) Chrome, with matching client hints.
//
// Rod emulates devices.LaptopWithMDPIScreen on every new page by default. That
// device hardcodes a Chrome/114 user agent and sends no client hints, while the
// engine underneath is whatever Chromium is installed (128 for Rod's own
// download). Anti-bot checks such as Cloudflare compare the two and fail the
// browser, so a challenge solved by our browser never clears.
type UserAgentOverride struct {
	override proto.EmulationSetUserAgentOverride
}

// probeTimeout bounds reading the browser's version and client hints, so a
// browser that will not open chrome://version cannot stall a launch.
const probeTimeout = 10 * time.Second

// ConfigureRealUserAgent reads the browser's own user agent and client hints,
// then keeps Rod's laptop viewport but swaps its user agent for the real one.
// Call it once after Connect and pass the result to NewStealthPage.
//
// It never fails a launch. Without client hints the real user agent is still
// used; without even the version, Rod's stock device stays and it returns nil.
func ConfigureRealUserAgent(b *rod.Browser) *UserAgentOverride {
	ctx, cancel := context.WithTimeout(b.GetContext(), probeTimeout)
	defer cancel()
	version, err := proto.BrowserGetVersion{}.Call(b.Context(ctx))
	if err != nil || version.UserAgent == "" {
		return nil
	}

	b.NoDefaultDevice()
	o := buildUserAgentOverride(version.UserAgent, readClientHints(b))

	dev := devices.LaptopWithMDPIScreen
	dev.UserAgent = o.override.UserAgent
	dev.AcceptLanguage = acceptLanguage
	b.DefaultDevice(dev.Landscape())
	return o
}

// readClientHints returns the browser's high-entropy client hints as JSON, or
// "" when they cannot be read. b must have no default device at this point,
// because Rod's device emulation strips client hints.
func readClientHints(b *rod.Browser) string {
	ctx, cancel := context.WithTimeout(b.GetContext(), probeTimeout)
	defer cancel()
	// navigator.userAgentData exists only in a secure context, which
	// about:blank is not. chrome://version is, and loads without network.
	page, err := b.Context(ctx).Page(proto.TargetCreateTarget{URL: "chrome://version"})
	if err != nil {
		return ""
	}
	// Close with a fresh, bounded context: the probe context may already be
	// spent, and a stalled close must not hang the launch either.
	defer func() {
		closeCtx, cancelClose := context.WithTimeout(b.GetContext(), 3*time.Second)
		defer cancelClose()
		_, _ = proto.TargetCloseTarget{TargetID: page.TargetID}.Call(b.Context(closeCtx))
	}()
	if err := page.WaitLoad(); err != nil {
		return ""
	}
	res, err := page.Eval(`() => navigator.userAgentData
		? navigator.userAgentData.getHighEntropyValues(
			["architecture", "bitness", "model", "platformVersion", "fullVersionList"])
			.then(v => JSON.stringify(v))
		: ""`)
	if err != nil {
		return ""
	}
	return res.Value.Str()
}

// clientHints is the subset of NavigatorUAData.getHighEntropyValues we copy.
type clientHints struct {
	Brands          []*proto.EmulationUserAgentBrandVersion `json:"brands"`
	FullVersionList []*proto.EmulationUserAgentBrandVersion `json:"fullVersionList"`
	Mobile          bool                                    `json:"mobile"`
	Platform        string                                  `json:"platform"`
	PlatformVersion string                                  `json:"platformVersion"`
	Architecture    string                                  `json:"architecture"`
	Bitness         string                                  `json:"bitness"`
	Model           string                                  `json:"model"`
}

// buildUserAgentOverride turns the native user agent and client hints into an
// override. Headless Chrome says "HeadlessChrome/" in the user agent and may
// list a "HeadlessChrome" brand; both become plain Chrome / Chromium. When the
// browser exposes no client hints the user agent is still fixed.
func buildUserAgentOverride(nativeUA, hintsJSON string) *UserAgentOverride {
	ua := strings.ReplaceAll(nativeUA, "HeadlessChrome/", "Chrome/")
	o := &UserAgentOverride{override: proto.EmulationSetUserAgentOverride{
		UserAgent:      ua,
		AcceptLanguage: acceptLanguage,
	}}

	var h clientHints
	if hintsJSON == "" || json.Unmarshal([]byte(hintsJSON), &h) != nil || len(h.Brands) == 0 {
		return o
	}
	o.override.Platform = navigatorPlatform(h.Platform)
	o.override.UserAgentMetadata = &proto.EmulationUserAgentMetadata{
		Brands:          renameHeadlessBrand(h.Brands),
		FullVersionList: renameHeadlessBrand(h.FullVersionList),
		Platform:        h.Platform,
		PlatformVersion: h.PlatformVersion,
		Architecture:    h.Architecture,
		Model:           h.Model,
		Mobile:          h.Mobile,
		Bitness:         h.Bitness,
	}
	return o
}

func renameHeadlessBrand(in []*proto.EmulationUserAgentBrandVersion) []*proto.EmulationUserAgentBrandVersion {
	out := make([]*proto.EmulationUserAgentBrandVersion, 0, len(in))
	for _, b := range in {
		if b == nil {
			continue
		}
		c := *b
		if c.Brand == "HeadlessChrome" {
			c.Brand = "Chromium"
		}
		out = append(out, &c)
	}
	return out
}

// navigatorPlatform maps the client hint platform to navigator.platform.
// An empty result leaves navigator.platform untouched.
func navigatorPlatform(p string) string {
	switch p {
	case "macOS":
		return "MacIntel"
	case "Windows":
		return "Win32"
	case "Linux":
		return "Linux x86_64"
	}
	return ""
}

// Apply sets the override on one page. Rod's device emulation drops client
// hints, so this must run after the page is created and before it navigates.
func (o *UserAgentOverride) Apply(p *rod.Page) error {
	if o == nil {
		return nil
	}
	return o.override.Call(p)
}

// UserAgent returns the user agent string pages report.
func (o *UserAgentOverride) UserAgent() string {
	if o == nil {
		return ""
	}
	return o.override.UserAgent
}

// NewStealthPage opens a stealth page and applies the override.
func NewStealthPage(b *rod.Browser, o *UserAgentOverride) (*rod.Page, error) {
	page, err := stealth.Page(b)
	if err != nil {
		return nil, err
	}
	if err := o.Apply(page); err != nil {
		page.Close()
		return nil, fmt.Errorf("user agent override: %w", err)
	}
	return page, nil
}
