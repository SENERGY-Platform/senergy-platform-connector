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

package process

import (
	"encoding/base64"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/SENERGY-Platform/platform-connector-lib/model"
	"github.com/SENERGY-Platform/platform-connector-lib/security"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/accesscheck"
)

const ownHub = "urn:infai:ses:hub:own"
const foreignHub = "urn:infai:ses:hub:foreign"

func testToken(claims string) security.JwtToken {
	enc := base64.RawURLEncoding
	return security.JwtToken("Bearer " + enc.EncodeToString([]byte(`{"alg":"none"}`)) + "." + enc.EncodeToString([]byte(claims)) + ".sig")
}

type mockTokens map[string]security.JwtToken

func (this mockTokens) GetCachedUserToken(username string, _ model.RemoteInfo) (security.JwtToken, error) {
	token, ok := this[username]
	if !ok {
		return "", errors.New("unknown user")
	}
	return token, nil
}

type mockHubs struct {
	mux        sync.Mutex
	accessible map[string]bool // hub id -> accessible for the test user
	err        error
	calls      int
}

func (this *mockHubs) ExistsHub(id string, _ security.JwtToken) (bool, error) {
	this.mux.Lock()
	defer this.mux.Unlock()
	this.calls++
	if this.err != nil {
		return true, this.err // like the real client: exists=true together with a transport error
	}
	return this.accessible[id], nil
}

func (this *mockHubs) callCount() int {
	this.mux.Lock()
	defer this.mux.Unlock()
	return this.calls
}

func newTestHandler(cacheDuration time.Duration) (*Handler, *mockHubs) {
	hubs := &mockHubs{accessible: map[string]bool{ownHub: true}}
	tokens := mockTokens{
		"user":  testToken(`{"sub":"user-id","realm_access":{"roles":["user"]}}`),
		"admin": testToken(`{"sub":"admin-id","realm_access":{"roles":["user","admin"]}}`),
	}
	return New(tokens, accesscheck.NewChecker(hubs.ExistsHub, cacheDuration)), hubs
}

type call func(h *Handler, clientId string, user string, topic string) (handler.Result, error)

var calls = map[string]call{
	"subscribe": func(h *Handler, clientId string, user string, topic string) (handler.Result, error) {
		return h.Subscribe(clientId, user, topic)
	},
	"publish": func(h *Handler, clientId string, user string, topic string) (handler.Result, error) {
		return h.Publish(clientId, user, topic, []byte("{}"), 2, 2)
	},
}

// A client chooses its client id freely, so a client id equal to the hub id must not replace the access check
// (SNRGY-5210).
func TestClientIdIsNoHubAccess(t *testing.T) {
	for name, do := range calls {
		t.Run(name, func(t *testing.T) {
			h, hubs := newTestHandler(time.Minute)
			result, err := do(h, foreignHub, "user", "processes/"+foreignHub+"/deployment")
			if result != handler.Rejected || !errors.Is(err, HubAccessDeniedError) {
				t.Errorf("expected rejection, got %v (err=%v)", result, err)
			}
			if hubs.callCount() != 1 {
				t.Errorf("expected one access check, got %v", hubs.callCount())
			}
		})
	}
}

func TestOwnHubIsAccepted(t *testing.T) {
	for name, do := range calls {
		t.Run(name, func(t *testing.T) {
			h, _ := newTestHandler(time.Minute)
			for _, clientId := range []string{ownHub, "any-client"} {
				result, err := do(h, clientId, "user", "processes/"+ownHub+"/state/engine/v1/x")
				if result != handler.Accepted || err != nil {
					t.Errorf("client id %v: expected acceptance, got %v (err=%v)", clientId, result, err)
				}
			}
		})
	}
}

func TestPositiveCheckIsCached(t *testing.T) {
	h, hubs := newTestHandler(time.Minute)
	for i := 0; i < 3; i++ {
		result, _ := h.Publish(ownHub, "user", "processes/"+ownHub+"/deployment", nil, 2, 0)
		if result != handler.Accepted {
			t.Fatalf("expected acceptance, got %v", result)
		}
	}
	if hubs.callCount() != 1 {
		t.Errorf("expected one access check for three publishes, got %v", hubs.callCount())
	}
}

func TestNegativeCheckIsNotCached(t *testing.T) {
	h, hubs := newTestHandler(time.Minute)
	h.Publish(foreignHub, "user", "processes/"+foreignHub+"/deployment", nil, 2, 0)
	hubs.accessible[foreignHub] = true // e.g. the hub got shared meanwhile
	result, err := h.Publish(foreignHub, "user", "processes/"+foreignHub+"/deployment", nil, 2, 0)
	if result != handler.Accepted || err != nil {
		t.Errorf("expected acceptance after the hub became accessible, got %v (err=%v)", result, err)
	}
	if hubs.callCount() != 2 {
		t.Errorf("expected two access checks, got %v", hubs.callCount())
	}
}

func TestCheckErrorIsNoAccess(t *testing.T) {
	h, hubs := newTestHandler(time.Minute)
	hubs.err = errors.New("connection refused")
	result, err := h.Subscribe(ownHub, "user", "processes/"+ownHub+"/#")
	if result != handler.Error || err == nil {
		t.Errorf("expected error, got %v (err=%v)", result, err)
	}
	hubs.err = nil
	h.Subscribe(ownHub, "user", "processes/"+ownHub+"/#")
	if hubs.callCount() != 2 {
		t.Errorf("an error must not be cached, got %v access checks", hubs.callCount())
	}
}

func TestAdminNeedsNoHubAccess(t *testing.T) {
	h, hubs := newTestHandler(time.Minute)
	for _, topic := range []string{"processes/+/state/engine/v1/#", "processes/" + foreignHub + "/cmd/engine/v1/desired"} {
		result, err := h.Subscribe("automation-engine", "admin", topic)
		if result != handler.Accepted || err != nil {
			t.Errorf("%v: expected acceptance, got %v (err=%v)", topic, result, err)
		}
	}
	if hubs.callCount() != 0 {
		t.Errorf("expected no access check for admins, got %v", hubs.callCount())
	}
}

func TestPlaceholderHubIsRejectedForUsers(t *testing.T) {
	h, hubs := newTestHandler(time.Minute)
	for _, topic := range []string{"processes/+/deployment", "processes/#"} {
		result, _ := h.Subscribe(ownHub, "user", topic)
		if result != handler.Rejected {
			t.Errorf("%v: expected rejection, got %v", topic, result)
		}
	}
	if hubs.callCount() != 0 {
		t.Errorf("expected no access check for placeholders, got %v", hubs.callCount())
	}
}

func TestOtherTopicsAreUnhandled(t *testing.T) {
	h, hubs := newTestHandler(time.Minute)
	result, err := h.Subscribe(ownHub, "user", "processesx/"+ownHub)
	if result != handler.Unhandled || err != nil {
		t.Errorf("expected unhandled, got %v (err=%v)", result, err)
	}
	if hubs.callCount() != 0 {
		t.Errorf("expected no access check, got %v", hubs.callCount())
	}
}
