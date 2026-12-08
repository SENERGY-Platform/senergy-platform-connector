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

package accesscheck

import (
	"errors"
	"testing"
	"time"

	"github.com/SENERGY-Platform/platform-connector-lib/security"
)

type fakeCheck struct {
	accessible map[string]bool
	err        error
	calls      int
}

func (this *fakeCheck) check(id string, _ security.JwtToken) (bool, error) {
	this.calls++
	if this.err != nil {
		return true, this.err // like the hub check: a positive answer together with a transport error
	}
	return this.accessible[id], nil
}

func TestCheckerCachesOnlyPositiveResults(t *testing.T) {
	f := &fakeCheck{accessible: map[string]bool{"a": true}}
	c := NewChecker(f.check, time.Minute)

	for i := 0; i < 3; i++ {
		if ok, err := c.IsAccessible("u", "a", ""); !ok || err != nil {
			t.Fatalf("expected access, got %v (err=%v)", ok, err)
		}
	}
	if f.calls != 1 {
		t.Errorf("a positive result is cached, got %v checks", f.calls)
	}

	c.IsAccessible("u", "b", "")
	f.accessible["b"] = true // e.g. created or shared meanwhile
	if ok, _ := c.IsAccessible("u", "b", ""); !ok {
		t.Error("a denial must not be cached")
	}
	if f.calls != 3 {
		t.Errorf("expected a new check after a denial, got %v checks", f.calls)
	}

	if ok, _ := c.IsAccessible("other", "a", ""); !ok || f.calls != 4 {
		t.Errorf("the access of one user must not be reused for another, got %v checks", f.calls)
	}
}

func TestCheckerDoesNotCacheErrors(t *testing.T) {
	f := &fakeCheck{accessible: map[string]bool{"a": true}, err: errors.New("connection refused")}
	c := NewChecker(f.check, time.Minute)
	if ok, err := c.IsAccessible("u", "a", ""); ok || err == nil {
		t.Errorf("an error is no access, got %v (err=%v)", ok, err)
	}
	f.err = nil
	c.IsAccessible("u", "a", "")
	c.IsAccessible("u", "a", "")
	if f.calls != 2 {
		t.Errorf("an error must not be cached, got %v checks", f.calls)
	}
}

func TestCheckerExpiry(t *testing.T) {
	f := &fakeCheck{accessible: map[string]bool{"a": true}}
	c := NewChecker(f.check, time.Minute)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.Now = func() time.Time { return now }
	c.IsAccessible("u", "a", "")
	now = now.Add(59 * time.Second)
	c.IsAccessible("u", "a", "")
	if f.calls != 1 {
		t.Fatalf("entry expired early, got %v checks", f.calls)
	}
	now = now.Add(time.Second)
	c.IsAccessible("u", "a", "")
	if f.calls != 2 {
		t.Errorf("expected a new check at expiry, got %v checks", f.calls)
	}
}

func TestCheckerDisabledCache(t *testing.T) {
	f := &fakeCheck{accessible: map[string]bool{"a": true}}
	c := NewChecker(f.check, 0)
	c.IsAccessible("u", "a", "")
	c.IsAccessible("u", "a", "")
	if f.calls != 2 {
		t.Errorf("expected no caching, got %v checks", f.calls)
	}
}

func TestCheckerRefusesAmbiguousIds(t *testing.T) {
	f := &fakeCheck{accessible: map[string]bool{"": true, ".": true, "..": true}}
	c := NewChecker(f.check, time.Minute)
	for _, id := range []string{"", ".", ".."} {
		if ok, _ := c.IsAccessible("u", id, ""); ok {
			t.Errorf("id %q must be refused", id)
		}
	}
	if f.calls != 0 {
		t.Errorf("expected no check, got %v", f.calls)
	}
}
