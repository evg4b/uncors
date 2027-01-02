// Copyright 2009 The Go Authors. All rights reserved.
// Portions Copyright 2026 Evgeny Abramovich. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:generate go run gen_encoding_table.go

// Package urlt parses URLs and implements query escaping.
// It is a fork of the Go standard library's net/url package with modifications
// for use in uncors (no Userinfo struct, simplified API).
//
// See RFC 3986. This package generally follows RFC 3986, except where
// it deviates for compatibility reasons.
// RFC 6874 followed for IPv6 zone literals.
package urlt

import (
	"errors"
	"fmt"
	"net/netip"
	base_url "net/url"
	"path"
	"slices"
	"strings"
)

const (
	upperhex  = "0123456789ABCDEF"
	escapeLen = len("%XX")
	opParse   = "parse"
)

var (
	errNestedPlaceholder   = errors.New("invalid placeholder in host: nested '{'")
	errEmptyPlaceholder    = errors.New("invalid placeholder in host: empty placeholder")
	errUnclosedPlaceholder = errors.New("invalid placeholder in host: unclosed '{'")
	errUnmatchedCloseBrace = errors.New("invalid placeholder in host: unmatched '}'")
	errBraceInQuery        = errors.New("net/url: invalid character in URL query: placeholders are only allowed in host")
	errControlCharacter    = errors.New("net/url: invalid control character in URL")
	errEmptyHost           = errors.New("empty host")
	errHostWithPath        = errors.New("host must not contain a path")
	errMissingScheme       = errors.New("missing protocol scheme")
	errEmptyURL            = errors.New("empty url")
	errInvalidRequestURI   = errors.New("invalid URI for request")
	errColonInFirstSegment = errors.New("first path segment in URL cannot contain colon")
	errInvalidUserinfo     = errors.New("net/url: invalid userinfo")
	errInvalidIPLiteral    = errors.New("invalid IP-literal")
	errMissingCloseBracket = errors.New("missing ']' in host")
	errInvalidSemicolon    = errors.New("invalid semicolon separator in query")
)

type invalidPortError string

func (e invalidPortError) Error() string {
	return fmt.Sprintf("invalid port %q after host", string(e))
}

func ishex(c byte) bool {
	return table[c]&hexChar != 0
}

// Precondition: ishex(c) is true.
func unhex(c byte) byte {
	return 9*(c>>6) + (c & 15)
}

// See the reference implementation in gen_encoding_table.go.
func shouldEscape(c byte, mode encoding) bool {
	return table[c]&mode == 0
}

// QueryUnescape does the inverse transformation of [QueryEscape],
// converting each 3-byte encoded substring of the form "%AB" into the
// hex-decoded byte 0xAB.
// It returns an error if any % is not followed by two hexadecimal
// digits.
func QueryUnescape(s string) (string, error) {
	return unescape(s, encodeQueryComponent)
}

// PathUnescape does the inverse transformation of [PathEscape],
// converting each 3-byte encoded substring of the form "%AB" into the
// hex-decoded byte 0xAB. It returns an error if any % is not followed
// by two hexadecimal digits.
//
// PathUnescape is identical to [QueryUnescape] except that it does not
// unescape '+' to ' ' (space).
func PathUnescape(s string) (string, error) {
	return unescape(s, encodePathSegment)
}

// unescape unescapes a string; the mode specifies
// which section of the URL string is being unescaped.
func unescape(s string, mode encoding) (string, error) {
	n, hasPlus, err := scanEscapes(s, mode)
	if err != nil {
		return "", err
	}

	if n == 0 && !hasPlus {
		return s, nil
	}

	unescapedPlusSign := byte('+')
	if mode == encodeQueryComponent {
		unescapedPlusSign = ' '
	}

	var t strings.Builder
	t.Grow(len(s) - 2*n)

	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '%':
			// scanEscapes established that unhex's precondition is
			// fulfilled for both s[i+1] and s[i+2].
			t.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
		case '+':
			t.WriteByte(unescapedPlusSign)
		default:
			t.WriteByte(s[i])
		}
	}

	return t.String(), nil
}

// scanEscapes checks that s is well-formed for the mode. It returns the number
// of %-escapes and whether s has a '+' that stands for a space.
func scanEscapes(s string, mode encoding) (int, bool, error) {
	var (
		n             int
		hasPlus       bool
		inPlaceholder bool
		err           error
	)

	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '%':
			err = checkEscape(s[i:], mode)
			n++
			i += escapeLen - 1
		case '+':
			hasPlus = mode == encodeQueryComponent
		case '{', '}':
			inPlaceholder, err = checkBrace(s[i:], mode, inPlaceholder)
		default:
			err = checkByte(s[i], mode)
		}

		if err != nil {
			return 0, false, err
		}
	}

	if mode == encodeHost && inPlaceholder {
		return 0, false, errUnclosedPlaceholder
	}

	return n, hasPlus, nil
}

// checkEscape checks the %-escape at the start of s.
func checkEscape(s string, mode encoding) error {
	if len(s) < escapeLen || !ishex(s[1]) || !ishex(s[2]) {
		return base_url.EscapeError(s[:min(len(s), escapeLen)])
	}

	s = s[:escapeLen]

	// https://tools.ietf.org/html/rfc6874#section-2
	// introduces %25 being allowed to escape a percent sign
	// in IPv6 scoped-address literals. Yay.
	if s == "%25" {
		return nil
	}

	// Per https://tools.ietf.org/html/rfc3986#page-21
	// in the host component %-encoding can only be used
	// for non-ASCII bytes.
	if mode == encodeHost && unhex(s[1]) < 8 {
		return base_url.EscapeError(s)
	}

	if mode == encodeZone {
		// RFC 6874 says basically "anything goes" for zone identifiers
		// and that even non-ASCII can be redundantly escaped,
		// but it seems prudent to restrict %-escaped bytes here to those
		// that are valid host name bytes in their unescaped form.
		// That is, you can use escaping in the zone identifier but not
		// to introduce bytes you couldn't just write directly.
		// But Windows puts spaces here! Yay.
		v := unhex(s[1])<<4 | unhex(s[2])
		if v != ' ' && shouldEscape(v, encodeHost) {
			return base_url.EscapeError(s)
		}
	}

	return nil
}

// checkBrace checks the brace at the start of s and reports whether
// a placeholder is open after it.
func checkBrace(s string, mode encoding, inPlaceholder bool) (bool, error) {
	if mode != encodeHost && mode != encodePath {
		return false, nil
	}

	if s[0] == '}' {
		if !inPlaceholder {
			return false, errUnmatchedCloseBrace
		}

		return false, nil
	}

	if inPlaceholder {
		return false, errNestedPlaceholder
	}

	if strings.HasPrefix(s, "{}") {
		return false, errEmptyPlaceholder
	}

	return true, nil
}

// checkByte checks that the unescaped byte c is allowed in the mode.
func checkByte(c byte, mode encoding) error {
	if (mode == encodeHost || mode == encodeZone) && c < 0x80 && shouldEscape(c, mode) {
		return base_url.InvalidHostError([]byte{c})
	}

	return nil
}

// QueryEscape escapes the string so it can be safely placed
// inside a [URL] query.
func QueryEscape(s string) string {
	return escape(s, encodeQueryComponent)
}

// PathEscape escapes the string so it can be safely placed inside a [URL] path segment,
// replacing special characters (including /) with %XX sequences as needed.
func PathEscape(s string) string {
	return escape(s, encodePathSegment)
}

func escape(s string, mode encoding) string {
	spaceCount, hexCount := countEscapes(s, mode)
	if spaceCount == 0 && hexCount == 0 {
		return s
	}

	var buf [64]byte

	t := buf[:0]
	if required := len(s) + 2*hexCount; required > len(buf) {
		t = make([]byte, 0, required)
	}

	for _, c := range []byte(s) {
		switch {
		case c == ' ' && mode == encodeQueryComponent:
			t = append(t, '+')
		case shouldEscape(c, mode):
			t = append(t, '%', upperhex[c>>4], upperhex[c&15])
		default:
			t = append(t, c)
		}
	}

	return string(t)
}

// countEscapes returns how many bytes of s are escaped as '+' and as %XX.
func countEscapes(s string, mode encoding) (int, int) {
	spaceCount, hexCount := 0, 0

	for _, c := range []byte(s) {
		if shouldEscape(c, mode) {
			if c == ' ' && mode == encodeQueryComponent {
				spaceCount++
			} else {
				hexCount++
			}
		}
	}

	return spaceCount, hexCount
}

func isAlpha(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func isDigit(c byte) bool {
	return '0' <= c && c <= '9'
}

// Maybe rawURL is of the form scheme:path.
// (Scheme must be [a-zA-Z][a-zA-Z0-9+.-]*)
// If so, return scheme, path; else return "", rawURL.
func getScheme(rawURL string) (string, string, error) {
	for i := range len(rawURL) {
		c := rawURL[i]

		switch {
		case isAlpha(c):
			continue
		case i > 0 && (isDigit(c) || strings.IndexByte("+-.", c) >= 0):
			continue
		case c == ':':
			if i == 0 {
				return "", "", errMissingScheme
			}

			return rawURL[:i], rawURL[i+1:], nil
		default:
			// we have encountered an invalid character,
			// so there is no valid scheme
			return "", rawURL, nil
		}
	}

	return "", rawURL, nil
}

// Parse parses a raw url into a [URL] structure.
//
// The url may be relative (a path, without a host) or absolute
// (starting with a scheme). Trying to parse a hostname and path
// without a scheme is invalid but may not necessarily return an
// error, due to parsing ambiguities.
func Parse(rawURL string) (*base_url.URL, error) {
	// Cut off #frag
	u, frag, _ := strings.Cut(rawURL, "#")

	url, err := parse(u, false)
	if err != nil {
		return nil, &base_url.Error{Op: opParse, URL: u, Err: err}
	}

	if frag == "" {
		return url, nil
	}

	err = setFragment(url, frag)
	if err != nil {
		return nil, &base_url.Error{Op: opParse, URL: rawURL, Err: err}
	}

	return url, nil
}

// ParseRequestURI parses a raw url into a [URL] structure. It assumes that
// url was received in an HTTP request, so the url is interpreted
// only as an absolute URI or an absolute path.
// The string url is assumed not to have a #fragment suffix.
// (Web browsers strip #fragment before sending the URL to a web server.)
func ParseRequestURI(rawURL string) (*base_url.URL, error) {
	url, err := parse(rawURL, true)
	if err != nil {
		return nil, &base_url.Error{Op: opParse, URL: rawURL, Err: err}
	}

	return url, nil
}

// parse parses a URL from a string in one of two contexts. If
// viaRequest is true, the URL is assumed to have arrived via an HTTP request,
// in which case only absolute URLs or path-absolute relative URLs are allowed.
// If viaRequest is false, all forms of relative URLs are allowed.
func parse(rawURL string, viaRequest bool) (*base_url.URL, error) {
	if stringContainsCTLByte(rawURL) {
		return nil, errControlCharacter
	}

	if rawURL == "" && viaRequest {
		return nil, errEmptyURL
	}

	url := new(base_url.URL)

	if rawURL == "*" {
		url.Path = "*"

		return url, nil
	}

	// Split off possible leading "http:", "mailto:", etc.
	// Cannot contain escaped characters.
	scheme, rest, err := getScheme(rawURL)
	if err != nil {
		return nil, err
	}

	url.Scheme = strings.ToLower(scheme)
	rest = cutQuery(url, rest)

	if url.Scheme != "" && !strings.HasPrefix(rest, "/") {
		// We consider rootless paths per RFC 3986 as opaque.
		url.Opaque = rest

		return url, nil
	}

	err = parseHierarchy(url, rest, viaRequest)
	if err != nil {
		return nil, err
	}

	if strings.ContainsAny(url.RawQuery, "{}") {
		return nil, errBraceInQuery
	}

	return url, nil
}

// cutQuery moves the query of rest to url and returns what precedes it.
func cutQuery(url *base_url.URL, rest string) string {
	if strings.HasSuffix(rest, "?") && strings.Count(rest, "?") == 1 {
		url.ForceQuery = true

		return rest[:len(rest)-1]
	}

	rest, url.RawQuery, _ = strings.Cut(rest, "?")

	return rest
}

// parseHierarchy sets the authority and the path of url from rest,
// which starts with a slash when url has a scheme.
func parseHierarchy(url *base_url.URL, rest string, viaRequest bool) error {
	err := checkRootless(rest, viaRequest)
	if err != nil {
		return err
	}

	if strings.HasPrefix(rest, "//") && (url.Scheme != "" || !viaRequest && !strings.HasPrefix(rest, "///")) {
		var authority string

		authority, rest = rest[2:], ""
		if i := strings.Index(authority, "/"); i >= 0 {
			authority, rest = authority[:i], authority[i:]
		}

		url.User, url.Host, err = parseAuthority(url.Scheme, authority)
		if err != nil {
			return err
		}
	} else if url.Scheme != "" {
		// OmitHost is set to true when rawURL has an empty host (authority).
		// See golang.org/issue/46059.
		url.OmitHost = true
	}

	// Set Path and, optionally, RawPath.
	// RawPath is a hint of the encoding of Path. We don't want to set it if
	// the default escaping of Path is equivalent, to help make sure that people
	// don't rely on it in general.
	return setPath(url, rest)
}

// checkRootless checks that rest is allowed in a URL without a scheme
// if it does not start with a slash.
func checkRootless(rest string, viaRequest bool) error {
	if strings.HasPrefix(rest, "/") {
		return nil
	}

	if viaRequest {
		return errInvalidRequestURI
	}

	// Avoid confusion with malformed schemes, like cache_object:foo/bar.
	// See golang.org/issue/16822.
	//
	// RFC 3986, §3.3:
	// In addition, a URI reference (Section 4.1) may be a relative-path reference,
	// in which case the first path segment cannot contain a colon (":") character.
	if segment, _, _ := strings.Cut(rest, "/"); strings.Contains(segment, ":") {
		// First path segment has colon. Not allowed in relative URL.
		return errColonInFirstSegment
	}

	return nil
}

func parseAuthority(scheme, authority string) (*base_url.Userinfo, string, error) {
	userinfo, hostPort, ok := strings.CutLast(authority, "@")
	if !ok {
		host, err := parseHost(scheme, authority)

		return nil, host, err
	}

	host, err := parseHost(scheme, hostPort)
	if err != nil {
		return nil, "", err
	}

	user, err := parseUserinfo(userinfo)
	if err != nil {
		return nil, "", err
	}

	return user, host, nil
}

func parseUserinfo(userinfo string) (*base_url.Userinfo, error) {
	if !validUserinfo(userinfo) {
		return nil, errInvalidUserinfo
	}

	username, password, hasPassword := strings.Cut(userinfo, ":")

	username, err := unescape(username, encodeUserPassword)
	if err != nil {
		return nil, err
	}

	if !hasPassword {
		return base_url.User(username), nil
	}

	password, err = unescape(password, encodeUserPassword)
	if err != nil {
		return nil, err
	}

	return base_url.UserPassword(username, password), nil
}

// parseHost parses host as an authority without user
// information. That is, as host[:port].
func parseHost(scheme, host string) (string, error) {
	openBracketIdx := strings.LastIndex(host, "[")
	if openBracketIdx > 0 {
		return "", errInvalidIPLiteral
	}

	if openBracketIdx == 0 {
		return parseIPLiteral(host)
	}

	if i := strings.Index(host, ":"); i != -1 {
		// RFC 3986 does not allow colons to appear in the host subcomponent.
		//
		// However, a number of databases including PostgreSQL and MongoDB
		// permit a comma-separated list of hosts (with optional ports) in the
		// host subcomponent.
		//
		// Since we historically permitted colons to appear in the host,
		// enforce strict colons only for http and https URLs.
		//
		// See https://go.dev/issue/75223 and https://go.dev/issue/78077.
		if scheme != "http" && scheme != "https" {
			i = strings.LastIndex(host, ":")
		}

		colonPort := host[i:]
		if !validOptionalPort(colonPort) {
			return "", invalidPortError(colonPort)
		}
	}

	return unescape(host, encodeHost)
}

// parseIPLiteral parses an IP-Literal in RFC 3986 and RFC 6874.
// E.g., "[fe80::1]", "[fe80::1%25en0]", "[fe80::1]:80".
func parseIPLiteral(host string) (string, error) {
	closeBracketIdx := strings.LastIndex(host, "]")
	if closeBracketIdx < 0 {
		return "", errMissingCloseBracket
	}

	colonPort := host[closeBracketIdx+1:]
	if !validOptionalPort(colonPort) {
		return "", invalidPortError(colonPort)
	}

	hostname, err := unescapeZonedHost(host[1:closeBracketIdx])
	if err != nil {
		return "", err
	}

	// Per RFC 3986, only a host identified by a valid
	// IPv6 address can be enclosed by square brackets.
	// This excludes any IPv4, but notably not IPv4-mapped addresses.
	addr, err := netip.ParseAddr(hostname)
	if err != nil {
		return "", fmt.Errorf("invalid host: %w", err)
	}

	if addr.Is4() {
		return "", errInvalidIPLiteral
	}

	return "[" + hostname + "]" + colonPort, nil
}

// unescapeZonedHost unescapes a host with an optional zone identifier.
//
// RFC 6874 defines that %25 (%-encoded percent) introduces
// the zone identifier, and the zone identifier can use basically
// any %-encoding it likes. That's different from the host, which
// can only %-encode non-ASCII bytes.
// We do impose some restrictions on the zone, to avoid stupidity
// like newlines.
func unescapeZonedHost(hostname string) (string, error) {
	zoneIdx := strings.Index(hostname, "%25")
	if zoneIdx < 0 {
		return unescape(hostname, encodeHost)
	}

	hostPart, err := unescape(hostname[:zoneIdx], encodeHost)
	if err != nil {
		return "", err
	}

	zonePart, err := unescape(hostname[zoneIdx:], encodeZone)
	if err != nil {
		return "", err
	}

	return hostPart + zonePart, nil
}

// setPath sets the Path and RawPath fields of the URL based on the provided
// escaped path p. It maintains the invariant that RawPath is only specified
// when it differs from the default encoding of the path.
// For example:
// - setPath("/foo/bar")   will set Path="/foo/bar" and RawPath=""
// - setPath("/foo%2fbar") will set Path="/foo/bar" and RawPath="/foo%2fbar"
// setPath will return an error only if the provided path contains an invalid
// escaping.
func setPath(u *base_url.URL, p string) error {
	path, err := unescape(p, encodePath)
	if err != nil {
		return err
	}

	u.Path = path
	if escp := escape(path, encodePath); p == escp {
		// Default encoding is fine.
		u.RawPath = ""
	} else {
		u.RawPath = p
	}

	return nil
}

// URL_EscapedPath returns the escaped form of u.Path.
// In general there are multiple possible escaped forms of any path.
// URL_EscapedPath returns u.RawPath when it is a valid escaping of u.Path.
// Otherwise URL_EscapedPath ignores u.RawPath and computes an escaped
// form on its own.
// The [URL_String] and [URL_RequestURI] functions use URL_EscapedPath to construct
// their results.
// In general, code should call URL_EscapedPath instead of
// reading u.RawPath directly.
func URL_EscapedPath(u *base_url.URL) string { // NOSONAR
	if u.RawPath != "" && validEncoded(u.RawPath, encodePath) {
		p, err := unescape(u.RawPath, encodePath)
		if err == nil && p == u.Path {
			return u.RawPath
		}
	}

	if u.Path == "*" {
		return "*" // don't escape (Issue 11202)
	}

	return escape(u.Path, encodePath)
}

// validEncoded reports whether s is a valid encoded path or fragment,
// according to mode.
// It must not contain any bytes that require escaping during encoding.
func validEncoded(s string, mode encoding) bool {
	for i := range len(s) {
		// RFC 3986, Appendix A.
		// pchar = unreserved / pct-encoded / sub-delims / ":" / "@".
		// shouldEscape is not quite compliant with the RFC,
		// so we check the sub-delims ourselves and let
		// shouldEscape handle the others.
		switch s[i] {
		case '!', '$', '&', '\'', '(', ')', '*', '+', ',', ';', '=', ':', '@':
			// ok
		case '[', ']':
			// ok - not specified in RFC 3986 but left alone by modern browsers
		case '%':
			// ok - percent encoded, will decode
		default:
			if shouldEscape(s[i], mode) {
				return false
			}
		}
	}

	return true
}

// setFragment is like setPath but for Fragment/RawFragment.
func setFragment(u *base_url.URL, f string) error {
	frag, err := unescape(f, encodeFragment)
	if err != nil {
		return err
	}

	u.Fragment = frag
	if escf := escape(frag, encodeFragment); f == escf {
		// Default encoding is fine.
		u.RawFragment = ""
	} else {
		u.RawFragment = f
	}

	return nil
}

// URL_EscapedFragment returns the escaped form of u.Fragment.
// In general there are multiple possible escaped forms of any fragment.
// URL_EscapedFragment returns u.RawFragment when it is a valid escaping of u.Fragment.
// Otherwise URL_EscapedFragment ignores u.RawFragment and computes an escaped
// form on its own.
// The [URL_String] function uses URL_EscapedFragment to construct its result.
// In general, code should call URL_EscapedFragment instead of
// reading u.RawFragment directly.
func URL_EscapedFragment(u *base_url.URL) string { // NOSONAR
	if u.RawFragment != "" && validEncoded(u.RawFragment, encodeFragment) {
		f, err := unescape(u.RawFragment, encodeFragment)
		if err == nil && f == u.Fragment {
			return u.RawFragment
		}
	}

	return escape(u.Fragment, encodeFragment)
}

// validOptionalPort reports whether port is either an empty string
// or matches /^:\d*$/.
func validOptionalPort(port string) bool {
	if port == "" {
		return true
	}

	if port[0] != ':' {
		return false
	}

	for _, b := range port[1:] {
		if b < '0' || b > '9' {
			return false
		}
	}

	return true
}

// URL_String reassembles the [URL] into a valid URL string.
// The general form of the result is one of:
//
//	scheme:opaque?query#fragment
//	scheme://userinfo@host/path?query#fragment
//
// If u.Opaque is non-empty, URL_String uses the first form;
// otherwise it uses the second form.
// Any non-ASCII characters in host are escaped.
// To obtain the path, URL_String uses URL_EscapedPath(u).
//
// In the second form, the following rules apply:
//   - if u.Scheme is empty, scheme: is omitted.
//   - if u.User is nil, userinfo@ is omitted.
//   - if u.Host is empty, host/ is omitted.
//   - if u.Scheme and u.Host are empty and u.User is nil,
//     the entire scheme://userinfo@host/ is omitted.
//   - if u.Host is non-empty and u.Path begins with a /,
//     the form host/path does not add its own /.
//   - if u.RawQuery is empty, ?query is omitted.
//   - if u.Fragment is empty, #fragment is omitted.
func URL_String(u *base_url.URL) string { // NOSONAR
	var buf strings.Builder

	password, _ := u.User.Password()
	buf.Grow(len(u.Scheme) + len(u.Opaque) + len(u.User.Username()) + len(password) + len(u.Host) +
		len(u.Path) + len(u.RawQuery) + len(u.RawFragment) + len("://"+":"+"@"+"/"+"./"+"?"+"#"))

	if u.Scheme != "" {
		buf.WriteString(u.Scheme)
		buf.WriteByte(':')
	}

	if u.Opaque != "" {
		buf.WriteString(u.Opaque)
	} else {
		writeAuthority(&buf, u)
		writePath(&buf, u)
	}

	if u.ForceQuery || u.RawQuery != "" {
		buf.WriteByte('?')
		buf.WriteString(u.RawQuery)
	}

	if u.Fragment != "" {
		buf.WriteByte('#')
		buf.WriteString(URL_EscapedFragment(u))
	}

	return buf.String()
}

func writeAuthority(buf *strings.Builder, u *base_url.URL) {
	hasAuthority := u.Host != "" || u.User != nil
	if !hasAuthority && (u.Scheme == "" || u.OmitHost) {
		return
	}

	if hasAuthority || u.Path != "" {
		buf.WriteString("//")
	}

	if u.User != nil {
		buf.WriteString(u.User.String())
		buf.WriteByte('@')
	}

	buf.WriteString(escape(u.Host, encodeHost))
}

func writePath(buf *strings.Builder, u *base_url.URL) {
	path := URL_EscapedPath(u)
	if path != "" && path[0] != '/' && u.Host != "" {
		buf.WriteByte('/')
	}

	if buf.Len() == 0 {
		// RFC 3986 §4.2
		// A path segment that contains a colon character (e.g., "this:that")
		// cannot be used as the first segment of a relative-path reference, as
		// it would be mistaken for a scheme name. Such a segment must be
		// preceded by a dot-segment (e.g., "./this:that") to make a relative-
		// path reference.
		if segment, _, _ := strings.Cut(path, "/"); strings.Contains(segment, ":") {
			buf.WriteString("./")
		}
	}

	buf.WriteString(path)
}

// Redacted is like [URL.String] but replaces any password with "xxxxx".
// Only the password in u.User is redacted.
func Redacted(u *base_url.URL) string {
	if u == nil {
		return ""
	}

	ru := *u
	if _, has := ru.User.Password(); has {
		ru.User = base_url.UserPassword(ru.User.Username(), "xxxxx")
	}

	return URL_String(&ru)
}

// ParseQuery parses the URL-encoded query string and returns
// a map listing the values specified for each key.
// ParseQuery always returns a non-nil map containing all the
// valid query parameters found; err describes the first decoding error
// encountered, if any.
//
// Query is expected to be a list of key=value settings separated by ampersands.
// A setting without an equals sign is interpreted as a key set to an empty
// value.
// Settings containing a non-URL-encoded semicolon are considered invalid.
func ParseQuery(query string) (base_url.Values, error) {
	m := make(base_url.Values)
	err := parseQuery(m, query)

	return m, err
}

func parseQuery(m base_url.Values, query string) error {
	var err error

	for query != "" {
		var key string

		key, query, _ = strings.Cut(query, "&")
		if strings.Contains(key, ";") {
			err = errInvalidSemicolon

			continue
		}

		if key == "" {
			continue
		}

		key, value, _ := strings.Cut(key, "=")

		key, err1 := QueryUnescape(key)
		if err1 != nil {
			if err == nil {
				err = err1
			}

			continue
		}

		value, err1 = QueryUnescape(value)
		if err1 != nil {
			if err == nil {
				err = err1
			}

			continue
		}

		m[key] = append(m[key], value)
	}

	return err
}

// Encode encodes the values into “URL encoded” form
// ("bar=baz&foo=quux") sorted by key.
func Encode(v base_url.Values) string {
	if len(v) == 0 {
		return ""
	}

	var buf strings.Builder
	// To minimize allocations, we eschew iterators and pre-size the slice in
	// which we collect v's keys.
	keys := make([]string, len(v))

	var i int
	for k := range v {
		keys[i] = k
		i++
	}

	slices.Sort(keys)

	for _, k := range keys {
		vs := v[k]
		keyEscaped := QueryEscape(k)

		for _, v := range vs {
			if buf.Len() > 0 {
				buf.WriteByte('&')
			}

			buf.WriteString(keyEscaped)
			buf.WriteByte('=')
			buf.WriteString(QueryEscape(v))
		}
	}

	return buf.String()
}

// mergePath returns the path of ref resolved against base,
// before its dot segments are removed.
func mergePath(base, ref string) string {
	switch {
	case ref == "":
		return base
	case ref[0] != '/':
		i := strings.LastIndex(base, "/")

		return base[:i+1] + ref
	default:
		return ref
	}
}

// resolvePath applies special path segments from refs and applies
// them to base, per RFC 3986.
func resolvePath(base, ref string) string {
	full := mergePath(base, ref)
	if full == "" {
		return ""
	}

	var (
		elem string
		dst  strings.Builder
	)

	first := true
	remaining := full
	// We want to return a leading '/', so write it now.
	dst.WriteByte('/')

	found := true
	for found {
		elem, remaining, found = strings.Cut(remaining, "/")
		if elem == "." {
			first = false
			// drop
			continue
		}

		if elem == ".." {
			// Ignore the leading '/' we already wrote.
			str := dst.String()[1:]
			before, _, ok := strings.CutLast(str, "/")

			dst.Reset()
			dst.WriteByte('/')

			if !ok {
				first = true
			} else {
				dst.WriteString(before)
			}
		} else {
			if !first {
				dst.WriteByte('/')
			}

			dst.WriteString(elem)

			first = false
		}
	}

	if elem == "." || elem == ".." {
		dst.WriteByte('/')
	}

	// We wrote an initial '/', but we don't want two.
	r := dst.String()
	if strings.HasPrefix(r, "//") {
		r = r[1:]
	}

	return r
}

// URL_Parse parses a [URL] in the context of the receiver. The provided URL
// may be relative or absolute. URL_Parse returns nil, err on parse
// failure, otherwise its return value is the same as [URL_ResolveReference].
func URL_Parse(u *base_url.URL, ref string) (*base_url.URL, error) { // NOSONAR
	refURL, err := Parse(ref)
	if err != nil {
		return nil, err
	}

	return URL_ResolveReference(u, refURL), nil
}

// URL_ResolveReference resolves a URI reference to an absolute URI from
// an absolute base URI u, per RFC 3986 Section 5.2. The URI reference
// may be relative or absolute. URL_ResolveReference always returns a new
// [URL] instance, even if the returned URL is identical to either the
// base or reference. If ref is an absolute URL, then URL_ResolveReference
// ignores base and returns a copy of ref.
func URL_ResolveReference(u *base_url.URL, ref *base_url.URL) *base_url.URL { // NOSONAR
	url := *ref
	if ref.Scheme == "" {
		url.Scheme = u.Scheme
	}

	if ref.Scheme != "" || ref.Host != "" || ref.User != nil {
		// The "absoluteURI" or "net_path" cases.
		// We can ignore the error from setPath since we know we provided a
		// validly-escaped path.
		_ = setPath(&url, resolvePath(URL_EscapedPath(ref), ""))

		return &url
	}

	if ref.Opaque != "" {
		url.User = nil
		url.Host = ""
		url.Path = ""

		return &url
	}

	inheritQuery(&url, u)

	if ref.Path == "" && u.Opaque != "" {
		url.Opaque = u.Opaque
		url.User = nil
		url.Host = ""
		url.Path = ""

		return &url
	}
	// The "abs_path" or "rel_path" cases.
	url.Host = u.Host
	url.User = u.User
	_ = setPath(&url, resolvePath(URL_EscapedPath(u), URL_EscapedPath(ref)))

	return &url
}

// inheritQuery copies the query and the fragment of base to ref
// when ref has no path and no query of its own.
func inheritQuery(ref, base *base_url.URL) {
	if ref.Path != "" || ref.ForceQuery || ref.RawQuery != "" {
		return
	}

	ref.RawQuery = base.RawQuery
	if ref.Fragment == "" {
		ref.Fragment = base.Fragment
		ref.RawFragment = base.RawFragment
	}
}

// URL_Query parses RawQuery and returns the corresponding values.
// It silently discards malformed value pairs.
// To check errors use [ParseQuery].
func URL_Query(u *base_url.URL) base_url.Values { // NOSONAR
	v, _ := ParseQuery(u.RawQuery)

	return v
}

// URL_RequestURI returns the encoded path?query or opaque?query
// string that would be used in an HTTP request for u.
func URL_RequestURI(u *base_url.URL) string { // NOSONAR
	result := u.Opaque
	if result == "" {
		result = URL_EscapedPath(u)
		if result == "" {
			result = "/"
		}
	} else if strings.HasPrefix(result, "//") {
		result = u.Scheme + ":" + result
	}

	if u.ForceQuery || u.RawQuery != "" {
		result += "?" + u.RawQuery
	}

	return result
}

// URL_Hostname returns u.Host, stripping any valid port number if present.
//
// If the result is enclosed in square brackets, as literal IPv6 addresses are,
// the square brackets are removed from the result.
func URL_Hostname(u *base_url.URL) string { // NOSONAR
	host, _ := splitHostPort(u.Host)

	return host
}

// URL_Port returns the port part of u.Host, without the leading colon.
//
// If u.Host doesn't contain a valid numeric port, URL_Port returns an empty string.
func URL_Port(u *base_url.URL) string { // NOSONAR
	_, port := splitHostPort(u.Host)

	return port
}

// splitHostPort separates host and port. If the port is not valid, it returns
// the entire input as host, and it doesn't check the validity of the host.
// Unlike net.SplitHostPort, but per RFC 3986, it requires ports to be numeric.
func splitHostPort(hostPort string) (string, string) {
	host, port := hostPort, ""

	colon := strings.LastIndexByte(host, ':')
	if colon != -1 && validOptionalPort(host[colon:]) {
		host, port = host[:colon], host[colon+1:]
	}

	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}

	return host, port
}

// URL_JoinPath returns a new [URL] with the provided path elements joined to
// any existing path and the resulting path cleaned of any ./ or ../ elements.
// Any sequences of multiple / characters will be reduced to a single /.
// Path elements must already be in escaped form, as produced by [PathEscape].
func URL_JoinPath(u *base_url.URL, elem ...string) *base_url.URL { // NOSONAR
	url, _ := joinPath(u, elem...)

	return url
}

func joinPath(u *base_url.URL, elem ...string) (*base_url.URL, error) {
	elem = append([]string{URL_EscapedPath(u)}, elem...)

	var p string

	if !strings.HasPrefix(elem[0], "/") {
		// Return a relative path if u is relative,
		// but ensure that it contains no ../ elements.
		elem[0] = "/" + elem[0]
		p = path.Join(elem...)[1:]
	} else {
		p = path.Join(elem...)
	}
	// path.Join will remove any trailing slashes.
	// Preserve at least one.
	if strings.HasSuffix(elem[len(elem)-1], "/") && !strings.HasSuffix(p, "/") {
		p += "/"
	}

	url := *u
	err := setPath(&url, p)

	return &url, err
}

// validUserinfo reports whether s is a valid userinfo string per RFC 3986
// Section 3.2.1:
//
//	userinfo    = *( unreserved / pct-encoded / sub-delims / ":" )
//	unreserved  = ALPHA / DIGIT / "-" / "." / "_" / "~"
//	sub-delims  = "!" / "$" / "&" / "'" / "(" / ")"
//	              / "*" / "+" / "," / ";" / "="
//
// It doesn't validate pct-encoded. The caller does that via func unescape.
//
// RFC 3986 section 3.2.1 does not allow '@' in userinfo.
// It is a delimiter between userinfo and host.
// However, URLs are diverse, and in some cases,
// the userinfo may contain an '@' character,
// for example, in "http://username:p@ssword@google.com",
// the string "username:p@ssword" should be treated as valid userinfo.
// Ref:
//
//	https://go.dev/issue/3439
//	https://go.dev/issue/22655
func validUserinfo(s string) bool {
	for _, c := range []byte(s) {
		if !isAlpha(c) && !isDigit(c) && strings.IndexByte("-._:~!$&'()*+,;=%@", c) < 0 {
			return false
		}
	}

	return true
}

// stringContainsCTLByte reports whether s contains any ASCII control character.
func stringContainsCTLByte(s string) bool {
	for i := range len(s) {
		b := s[i]
		if b < ' ' || b == 0x7f {
			return true
		}
	}

	return false
}

// JoinPath returns a [URL] string with the provided path elements joined to
// the existing path of base and the resulting path cleaned of any ./ or ../ elements.
// Path elements must already be in escaped form, as produced by [PathEscape].
func JoinPath(base string, elem ...string) (string, error) {
	url, err := Parse(base)
	if err != nil {
		return "", err
	}

	res, err := joinPath(url, elem...)
	if err != nil {
		return "", err
	}

	return URL_String(res), nil
}
