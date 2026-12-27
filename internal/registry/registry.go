// Package registry asks the places images come from what is newest.
package registry

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// Login opens a registry. An empty one asks as a stranger, which public images allow.
type Login struct {
	User       string
	Password   string
	SkipVerify bool // take any certificate
}

func (l Login) auth() authn.Authenticator {
	if l.User == "" && l.Password == "" {
		return authn.Anonymous
	}
	return &authn.Basic{Username: l.User, Password: l.Password}
}

func (l Login) over(web http.RoundTripper) http.RoundTripper {
	t, ok := web.(*http.Transport)
	if !l.SkipVerify || !ok {
		return web
	}
	t = t.Clone()
	t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- a setting, off by default
	return t
}

// Newest is what a registry has for an image.
type Newest struct {
	Tag    string // the tag to run, which is the same one when only its content changed
	Digest string
	Bigger string // a version whose first number is higher, or empty
}

// ErrNoLogin means the registry wants a login we don't have.
var ErrNoLogin = errors.New("no login")

// Host returns the registry an image comes from. A name without one means Docker Hub.
func Host(image string) (string, error) {
	r, err := name.ParseReference(image)
	if err != nil {
		return "", fmt.Errorf("%q isn't an image name", image)
	}
	return canonical(r.Context().RegistryStr()), nil
}

func canonical(host string) string {
	if host == "index.docker.io" || host == "registry-1.docker.io" {
		return "docker.io"
	}
	return host
}

// Same says whether an address typed in the settings names a registry.
func Same(typed, host string) bool {
	return canonical(bare(typed)) == host
}

func bare(address string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(address, "https://"), "http://"), "/")
}

// Find asks for the newest version of an image. With sameTag, only newer content under
// the same tag counts.
func Find(ctx context.Context, image string, sameTag bool, l Login, web http.RoundTripper) (Newest, error) {
	ref, err := name.ParseReference(image)
	if err != nil {
		return Newest{}, fmt.Errorf("%q isn't an image name", image)
	}
	tag, ok := ref.(name.Tag)
	if !ok {
		return Newest{}, errors.New("it is pinned to one exact image, so there is nothing newer")
	}
	opts := []remote.Option{remote.WithContext(ctx), remote.WithTransport(l.over(web)), remote.WithAuth(l.auth())}
	out := Newest{Tag: tag.TagStr()}
	if v, ok := parse(out.Tag); ok && !sameTag {
		tags, err := remote.List(tag.Context(), opts...)
		if err != nil {
			return Newest{}, explain(err)
		}
		out.Tag = newest(v, tags, false).text
		if top := newest(v, tags, true); top.nums[0] != v.nums[0] {
			out.Bigger = top.text
		}
	}
	d, err := remote.Head(tag.Context().Tag(out.Tag), opts...)
	if err != nil {
		return Newest{}, explain(err)
	}
	out.Digest = d.Digest.String()
	return out, nil
}

// Try signs in to a registry and returns what went wrong, if anything did.
func Try(ctx context.Context, address string, l Login, web http.RoundTripper) error {
	host := bare(address)
	if canonical(host) == "docker.io" {
		host = name.DefaultRegistry
	}
	reg, err := name.NewRegistry(host)
	if err != nil {
		return fmt.Errorf("%q isn't a registry's address", address)
	}
	web = l.over(web)
	signed, err := transport.NewWithContext(ctx, reg, l.auth(), web, nil)
	if err != nil {
		return refused(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reg.Scheme()+"://"+reg.RegistryStr()+"/v2/", nil)
	if err != nil {
		return err
	}
	res, err := signed.RoundTrip(req)
	if err != nil {
		return refused(err)
	}
	defer func() { _ = res.Body.Close() }()
	return refused(transport.CheckError(res, http.StatusOK))
}

func refused(err error) error {
	if err = explain(err); errors.Is(err, ErrNoLogin) {
		return errors.New("it didn't accept that login")
	}
	return err
}

func explain(err error) error {
	var t *transport.Error
	if errors.As(err, &t) {
		switch t.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return ErrNoLogin
		case http.StatusNotFound:
			return errors.New("the registry doesn't have this image")
		case http.StatusTooManyRequests:
			return errors.New("the registry says it was asked too often")
		}
	}
	return err
}

// version is a tag that is a version number, with whatever stands around the number.
type version struct {
	text   string
	before string
	after  string
	nums   []int
}

var versionTag = regexp.MustCompile(`^(v?)(\d+(?:\.\d+)*)((?:-[A-Za-z][\w.-]*)?)$`)

func parse(tag string) (version, bool) {
	m := versionTag.FindStringSubmatch(tag)
	if m == nil {
		return version{}, false
	}
	v := version{text: tag, before: m[1], after: m[3]}
	for part := range strings.SplitSeq(m[2], ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return version{}, false
		}
		v.nums = append(v.nums, n)
	}
	return v, true
}

// newest picks the highest version written the same way: 1.27-alpine only ever becomes
// another x.y-alpine. A lone number that is far larger is a date or a build, not a version.
func newest(now version, tags []string, big bool) version {
	best := now
	for _, t := range tags {
		v, ok := parse(t)
		if ok && v.before == now.before && v.after == now.after && len(v.nums) == len(now.nums) &&
			(v.nums[0] == now.nums[0] || big && v.nums[0]-now.nums[0] < 100) &&
			slices.Compare(v.nums, best.nums) > 0 {
			best = v
		}
	}
	return best
}

// With returns the image name with another tag.
func With(image, tag string) (string, error) {
	ref, err := name.NewTag(image)
	if err != nil {
		return "", err
	}
	base := strings.TrimSuffix(image, ":"+ref.TagStr())
	return base + ":" + tag, nil
}
