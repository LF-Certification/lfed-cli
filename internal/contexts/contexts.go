package contexts

import (
	"strings"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

type Name string

const (
	Dev     Name = "dev"
	Staging Name = "staging"
	Prod    Name = "prod"
)

type Context struct {
	Name Name

	Auth0Domain string

	Issuer string

	Audience string

	ClientID string
}

func (c Context) APIBaseURL() string {
	return strings.TrimSuffix(c.Audience, "/")
}

var table = []Context{
	{
		Name:        Dev,
		Auth0Domain: "linuxfoundation-dev.auth0.com",
		Issuer:      "https://linuxfoundation-dev.auth0.com/",
		Audience:    "https://api.dev.ed.linuxfoundation.org/",
		ClientID:    "z6q9Z85f5CG3t3djZaIRMHu7g1DAARts",
	},
	{
		Name:        Staging,
		Auth0Domain: "linuxfoundation-staging.auth0.com",
		Issuer:      "https://linuxfoundation-staging.auth0.com/",
		Audience:    "https://api.staging.ed.linuxfoundation.org/",
		ClientID:    "B1nLWCsJLD37vTlPOh6Gihe9bSm5EAo2",
	},
	{
		Name:        Prod,
		Auth0Domain: "sso.linuxfoundation.org",
		Issuer:      "https://sso.linuxfoundation.org/",
		Audience:    "https://api.ed.linuxfoundation.org/",
		ClientID:    "DNpDz5k86PuP0ynrDQ8BRFoNCQwrVCsO",
	},
}

// ErrNoContext is a usage error: the command needs a context and the
// flag, the variable and the config file give none.
var ErrNoContext error = clierr.New(clierr.Usage, "no context is set").WithRun("lfed context use <dev|staging|prod>")

func All() []Context {
	out := make([]Context, len(table))
	copy(out, table)
	return out
}

func Names() []string {
	out := make([]string, len(table))
	for i, c := range table {
		out[i] = string(c.Name)
	}
	return out
}

func Lookup(name string) (Context, error) {
	for _, c := range table {
		if string(c.Name) == name {
			return c, nil
		}
	}
	return Context{}, clierr.Errorf(clierr.Usage, "unknown context %q; expected one of %s", name, strings.Join(Names(), ", "))
}

func Resolve(flag, env, stored string) (Context, error) {
	for _, candidate := range []string{flag, env, stored} {
		if candidate != "" {
			return Lookup(candidate)
		}
	}
	return Context{}, ErrNoContext
}
