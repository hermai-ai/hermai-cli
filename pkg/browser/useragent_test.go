package browser

import "testing"

func TestBuildUserAgentOverrideHeadlessWithHints(t *testing.T) {
	native := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/128.0.0.0 Safari/537.36"
	hints := `{"brands":[{"brand":"Not;A=Brand","version":"24"},{"brand":"HeadlessChrome","version":"128"}],
		"fullVersionList":[{"brand":"HeadlessChrome","version":"128.0.6568.0"}],
		"mobile":false,"platform":"macOS","platformVersion":"15.0.0","architecture":"arm","bitness":"64","model":""}`

	o := buildUserAgentOverride(native, hints)

	want := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"
	if o.UserAgent() != want {
		t.Fatalf("user agent = %q, want %q", o.UserAgent(), want)
	}
	if o.override.AcceptLanguage != acceptLanguage {
		t.Fatalf("accept language = %q", o.override.AcceptLanguage)
	}
	if o.override.Platform != "MacIntel" {
		t.Fatalf("navigator.platform = %q, want MacIntel", o.override.Platform)
	}
	m := o.override.UserAgentMetadata
	if m == nil {
		t.Fatal("no client hint metadata")
	}
	if m.Brands[1].Brand != "Chromium" || m.Brands[1].Version != "128" {
		t.Fatalf("brands = %+v, want HeadlessChrome renamed to Chromium", *m.Brands[1])
	}
	if m.FullVersionList[0].Brand != "Chromium" || m.FullVersionList[0].Version != "128.0.6568.0" {
		t.Fatalf("full version list = %+v", *m.FullVersionList[0])
	}
	if m.Platform != "macOS" || m.PlatformVersion != "15.0.0" || m.Architecture != "arm" || m.Bitness != "64" {
		t.Fatalf("metadata = %+v", *m)
	}
}

func TestBuildUserAgentOverrideKeepsNativeBrands(t *testing.T) {
	native := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36"
	hints := `{"brands":[{"brand":"Chromium","version":"158"},{"brand":"Not.A/Brand","version":"24"},{"brand":"Brave","version":"158"}],"mobile":false,"platform":"macOS"}`

	o := buildUserAgentOverride(native, hints)

	if o.UserAgent() != native {
		t.Fatalf("user agent changed: %q", o.UserAgent())
	}
	b := o.override.UserAgentMetadata.Brands
	if len(b) != 3 || b[2].Brand != "Brave" {
		t.Fatalf("brands = %v", b)
	}
}

func TestBuildUserAgentOverrideWithoutHintsStillFixesUserAgent(t *testing.T) {
	for _, hints := range []string{"", "not json", `{"brands":[]}`} {
		o := buildUserAgentOverride("X HeadlessChrome/128.0.0.0 Y", hints)
		if o.UserAgent() != "X Chrome/128.0.0.0 Y" {
			t.Fatalf("hints %q: user agent = %q", hints, o.UserAgent())
		}
		if o.override.UserAgentMetadata != nil {
			t.Fatalf("hints %q: unexpected metadata", hints)
		}
	}
}

func TestUserAgentOverrideNilIsNoop(t *testing.T) {
	var o *UserAgentOverride
	if err := o.Apply(nil); err != nil {
		t.Fatal(err)
	}
	if o.UserAgent() != "" {
		t.Fatal("nil override reported a user agent")
	}
}
