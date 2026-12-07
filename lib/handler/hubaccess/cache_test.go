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

package hubaccess

import (
	"testing"
	"time"
)

func cacheSize(c *hubCheckCache) int {
	c.mux.Lock()
	defer c.mux.Unlock()
	return len(c.expiry)
}

func TestHubCheckCacheBound(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := newHubCheckCache(time.Minute, 3)
	for i, hub := range []string{"a", "b", "c"} {
		c.add(hubCheckKey{user: "u", hubId: hub}, start.Add(time.Duration(i)*time.Second))
	}
	if cacheSize(c) != 3 {
		t.Fatalf("expected 3 entries, got %v", cacheSize(c))
	}
	// refreshing a present key must not drop the others
	c.add(hubCheckKey{user: "u", hubId: "a"}, start.Add(3*time.Second))
	if cacheSize(c) != 3 {
		t.Fatalf("expected 3 entries after refresh, got %v", cacheSize(c))
	}
	c.add(hubCheckKey{user: "u", hubId: "d"}, start.Add(4*time.Second))
	if cacheSize(c) != 1 || !c.has(hubCheckKey{user: "u", hubId: "d"}, start.Add(5*time.Second)) {
		t.Fatalf("expected only the new entry after exceeding the bound, got %v", cacheSize(c))
	}
}

func TestHubCheckCachePrune(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := newHubCheckCache(time.Minute, 100)
	c.add(hubCheckKey{user: "u", hubId: "a"}, start)
	c.add(hubCheckKey{user: "u", hubId: "b"}, start.Add(30*time.Second))
	c.add(hubCheckKey{user: "u", hubId: "c"}, start.Add(time.Minute))
	// at start+1m the first prune is due: "a" has expired, "b" has not
	if cacheSize(c) != 2 || c.has(hubCheckKey{user: "u", hubId: "a"}, start) {
		t.Fatalf("expected expired entry to be pruned, got %v entries", cacheSize(c))
	}
	// at start+2m b and c have expired as well
	c.add(hubCheckKey{user: "u", hubId: "d"}, start.Add(2*time.Minute))
	if cacheSize(c) != 1 {
		t.Fatalf("expected b and c pruned, got %v entries", cacheSize(c))
	}
}
