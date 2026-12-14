package pve

import (
	"context"
	"encoding/json/v2"
)

// GuestAgentError reports a QGA command failure inside a successful HTTP response.
type GuestAgentError struct {
	Class       string `json:"class"`
	Description string `json:"desc"`
}

func (e *GuestAgentError) Error() string { return "pve: guest agent command failed" }

func guestRequest(ctx context.Context, r route, method string, params any) (Object, error) {
	data, err := request[Object](ctx, r, method, params)
	if err != nil {
		return nil, err
	}
	if raw := data["result"]; raw.Kind() == '{' {
		var result struct {
			Error *GuestAgentError `json:"error"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, err
		}
		if result.Error != nil {
			return data, result.Error
		}
	}
	return data, nil
}
