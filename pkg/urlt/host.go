package urlt

import "strings"

type Host struct {
	Scheme   string
	Hostname string
	Port     string
}

// String reassembles the Host into its canonical URL form
// (scheme://hostname:port). The scheme and port parts are omitted when empty.
// IPv6 hostnames are wrapped in square brackets.
func (h Host) String() string {
	var b strings.Builder

	if h.Scheme != "" {
		b.WriteString(h.Scheme)
		b.WriteString("://")
	}

	b.WriteString(h.bracketedHostname())

	if h.Port != "" {
		b.WriteByte(':')
		b.WriteString(h.Port)
	}

	return b.String()
}

// HostPort returns the "hostname:port" form without the scheme. When the port
// is empty only the hostname is returned. IPv6 hostnames are wrapped in
// square brackets.
func (h Host) HostPort() string {
	if h.Port == "" {
		return h.bracketedHostname()
	}

	return h.bracketedHostname() + ":" + h.Port
}

// MarshalText encodes the Host as its String form.
func (h Host) MarshalText() ([]byte, error) {
	return []byte(h.String()), nil
}

// UnmarshalText decodes the Host with ParseHost.
func (h *Host) UnmarshalText(text []byte) error {
	parsed, err := ParseHost(string(text))
	if err != nil {
		return err
	}

	*h = *parsed

	return nil
}

func (h Host) bracketedHostname() string {
	if strings.Contains(h.Hostname, ":") {
		return "[" + h.Hostname + "]"
	}

	return h.Hostname
}

func ParseHost(rawURL string) (*Host, error) {
	if rawURL == "" {
		return nil, errEmptyHost
	}

	if stringContainsCTLByte(rawURL) {
		return nil, errControlCharacter
	}

	if !strings.Contains(rawURL, "//") {
		rawURL = "//" + rawURL
	}

	scheme, rest, err := getScheme(rawURL)
	if err != nil {
		return nil, err
	}

	host := new(Host)
	host.Scheme = strings.ToLower(scheme)

	rest = strings.TrimPrefix(rest, "//")

	if strings.Contains(rest, "/") {
		return nil, errHostWithPath
	}

	hostWithPort, err := parseHost(host.Scheme, rest)
	if err != nil {
		return nil, err
	}

	hostName, port := splitHostPort(hostWithPort)

	host.Hostname = hostName
	host.Port = port

	return host, nil
}
