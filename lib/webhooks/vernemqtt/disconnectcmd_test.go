/*
 * Copyright 2026 InfAI (CC SES)
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *    http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package vernemqtt

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
)

// unreachableUrl returns an address on which nothing listens.
func unreachableUrl(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// The management API takes its key as user name in the url; a failed call must not carry the key into the
// error, which is logged and returned to the caller of the disconnect command.
func TestAdminApiErrorsHideTheApiKey(t *testing.T) {
	const key = "test-api-key"
	reachableFails := "http://" + key + "@" + unreachableUrl(t)
	unparsable := "http://" + key + "@vernemq:port"

	for name, apiUrl := range map[string]string{"transport error": reachableFails, "invalid url": unparsable} {
		t.Run(name, func(t *testing.T) {
			_, err := listSessionsClientIdsOfUser(apiUrl, "user")
			if err == nil {
				t.Fatal("expected an error from listSessionsClientIdsOfUser")
			}
			if strings.Contains(err.Error(), key) {
				t.Errorf("listSessionsClientIdsOfUser error shows the API key: %v", err)
			}
			err = disconnectClient(apiUrl, "client")
			if err == nil {
				t.Fatal("expected an error from disconnectClient")
			}
			if strings.Contains(err.Error(), key) {
				t.Errorf("disconnectClient error shows the API key: %v", err)
			}
		})
	}
}

func TestRedactUrlErrorKeepsTheAddress(t *testing.T) {
	addr := unreachableUrl(t)
	_, err := listSessionsClientIdsOfUser("http://test-api-key@"+addr, "user")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), addr) {
		t.Errorf("expected the address in the error for diagnosis, got %v", err)
	}
}

func TestRedactUrlErrorReturnsACopy(t *testing.T) {
	const raw = "http://test-api-key@vernemq:8888/api/v1/session/show"
	original := &url.Error{Op: "Get", URL: raw, Err: context.DeadlineExceeded}

	for name, err := range map[string]error{
		"direct":  original,
		"wrapped": fmt.Errorf("outer: %w", original),
	} {
		t.Run(name, func(t *testing.T) {
			redacted := redactUrlError(err)
			if strings.Contains(redacted.Error(), "test-api-key") {
				t.Errorf("redacted error shows the API key: %v", redacted)
			}
			if !strings.Contains(redacted.Error(), "vernemq:8888/api/v1/session/show") {
				t.Errorf("redacted error lost the address: %v", redacted)
			}
			if !errors.Is(redacted, context.DeadlineExceeded) {
				t.Errorf("redacted error lost its cause: %v", redacted)
			}
			if original.URL != raw {
				t.Errorf("the given error was changed: %q", original.URL)
			}
		})
	}
}

func TestRedactUrlErrorLeavesOtherErrors(t *testing.T) {
	err := errors.New("no url error")
	if redactUrlError(err) != err {
		t.Error("expected an error without *url.Error to be returned as is")
	}
	withoutUser := &url.Error{Op: "Get", URL: "http://vernemq:8888", Err: context.Canceled}
	if got := redactUrlError(withoutUser).Error(); got != withoutUser.Error() {
		t.Errorf("expected an unchanged text for a url without user info, got %q", got)
	}
}
