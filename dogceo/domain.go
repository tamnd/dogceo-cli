package dogceo

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes dogceo as a kit Domain driver.
//
// A multi-domain host (ant) enables it with a single blank import:
//
//	import _ "github.com/tamnd/dogceo-cli/dogceo"
//
// The same Domain also builds the standalone dogceo binary (see cli.NewApp).
func init() { kit.Register(Domain{}) }

// Domain is the dogceo driver.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "dogceo",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "dogceo",
			Short:  "Dog breeds and images from dog.ceo",
			Long: `dogceo fetches dog breeds and random dog images from the public Dog CEO API.
No login or API key required.`,
			Site: Host,
			Repo: "https://github.com/tamnd/dogceo-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// random: random dog images (optionally filtered by breed)
	kit.Handle(app, kit.OpMeta{
		Name:    "random",
		Group:   "read",
		List:    true,
		Summary: "Fetch random dog image(s)",
	}, randomOp)

	// breeds: list all dog breeds
	kit.Handle(app, kit.OpMeta{
		Name:    "breeds",
		Group:   "read",
		List:    true,
		Summary: "List all dog breeds",
	}, breedsOp)

	// images: all images for a breed
	kit.Handle(app, kit.OpMeta{
		Name:    "images",
		Group:   "read",
		List:    true,
		Summary: "Fetch images for a breed",
		Args:    []kit.Arg{{Name: "breed", Help: "breed name (e.g. labrador or hound/afghan)"}},
	}, imagesOp)

	// sub-breeds: list sub-breeds for a breed
	kit.Handle(app, kit.OpMeta{
		Name:    "sub-breeds",
		Group:   "read",
		List:    true,
		Summary: "List sub-breeds for a breed",
		Args:    []kit.Arg{{Name: "breed", Help: "breed name (e.g. hound)"}},
	}, subBreedsOp)
}

// newClient builds the client from host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := DefaultConfig()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.Timeout = cfg.Timeout
	}
	return NewClient(c), nil
}

// --- inputs ---

type randomInput struct {
	Breed  string        `kit:"flag" help:"breed name (e.g. labrador) or 'breed/sub-breed' (e.g. hound/afghan)"`
	Count  int           `kit:"flag,inherit" help:"number of random images (1-50)" default:"1"`
	Delay  time.Duration `kit:"flag,inherit" help:"minimum spacing between requests"`
	Client *Client       `kit:"inject"`
}

type breedsInput struct {
	Limit  int           `kit:"flag,inherit" help:"max results"`
	Delay  time.Duration `kit:"flag,inherit" help:"minimum spacing between requests"`
	Client *Client       `kit:"inject"`
}

type imagesInput struct {
	Breed  string        `kit:"arg" help:"breed name (e.g. labrador or hound/afghan)"`
	Limit  int           `kit:"flag,inherit" help:"max images" default:"10"`
	Delay  time.Duration `kit:"flag,inherit" help:"minimum spacing between requests"`
	Client *Client       `kit:"inject"`
}

type subBreedsInput struct {
	Breed  string        `kit:"arg" help:"breed name (e.g. hound)"`
	Delay  time.Duration `kit:"flag,inherit" help:"minimum spacing between requests"`
	Client *Client       `kit:"inject"`
}

// --- handlers ---

func randomOp(ctx context.Context, in randomInput, emit func(Image) error) error {
	count := in.Count
	if count < 1 {
		count = 1
	}
	items, err := in.Client.Random(ctx, in.Breed, count)
	if err != nil {
		return mapErr(err)
	}
	for _, item := range items {
		if err := emit(item); err != nil {
			return err
		}
	}
	return nil
}

func breedsOp(ctx context.Context, in breedsInput, emit func(Breed) error) error {
	items, err := in.Client.Breeds(ctx, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, item := range items {
		if err := emit(item); err != nil {
			return err
		}
	}
	return nil
}

func imagesOp(ctx context.Context, in imagesInput, emit func(Image) error) error {
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	items, err := in.Client.Images(ctx, in.Breed, limit)
	if err != nil {
		return mapErr(err)
	}
	for _, item := range items {
		if err := emit(item); err != nil {
			return err
		}
	}
	return nil
}

func subBreedsOp(ctx context.Context, in subBreedsInput, emit func(Breed) error) error {
	items, err := in.Client.SubBreeds(ctx, in.Breed)
	if err != nil {
		return mapErr(err)
	}
	for _, item := range items {
		if err := emit(item); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver ---

// isBreedLike returns true if the input looks like a breed name:
// only letters, hyphens, and optional slash for sub-breed.
func isBreedLike(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) && r != '-' && r != '/' {
			return false
		}
	}
	return true
}

// Classify turns an input into the canonical (type, id).
func (Domain) Classify(input string) (uriType, id string, err error) {
	if input == "" {
		return "", "", errs.Usage("empty dogceo reference")
	}
	// URL-like
	if strings.HasPrefix(input, "http://") || strings.HasPrefix(input, "https://") {
		return "url", input, nil
	}
	// breed-like: letters, hyphens, optional slash
	return "breed", input, nil
}

// Locate returns the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "breed":
		return "https://dog.ceo/api/breed/" + id + "/images", nil
	case "url":
		return id, nil
	default:
		return "", errs.Usage("dogceo has no resource type %q", uriType)
	}
}

// mapErr converts a library error into the kit error kind.
func mapErr(err error) error {
	return err
}
