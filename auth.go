package pve

import (
	"context"
	"errors"
	"strings"
)

// TFAChallenge requests a second login with a signed challenge and a factor response.
type TFAChallenge struct {
	Username string
	Ticket   string
}

func (*TFAChallenge) Error() string { return "pve: second factor required" }

// Login returns a new client and does not retain the password or change the caller.
func (c *Client) Login(ctx context.Context, params AccessCreateTicketParams) (*Client, error) {
	session := &Client{base: c.base, http: c.http}
	result, err := session.Access().CreateTicket(ctx, params)
	if err != nil {
		return nil, err
	}
	if result.Ticket == nil || *result.Ticket == "" || result.Username == "" {
		return nil, errors.New("pve: login returned no ticket or username")
	}
	if strings.HasPrefix(*result.Ticket, "PVE:!tfa!") {
		return nil, &TFAChallenge{Username: result.Username, Ticket: *result.Ticket}
	}
	if result.CSRFPreventionToken == nil || *result.CSRFPreventionToken == "" {
		return nil, errors.New("pve: login returned no CSRF prevention token")
	}
	session.username = result.Username
	session.ticket = *result.Ticket
	session.csrf = *result.CSRFPreventionToken
	return session, nil
}

// Renew exchanges a still-valid login ticket for a new client.
func (c *Client) Renew(ctx context.Context) (*Client, error) {
	if c.username == "" {
		return nil, errors.New("pve: renewal requires a client returned by Login")
	}
	return c.Login(ctx, AccessCreateTicketParams{Username: c.username, Password: c.ticket})
}
