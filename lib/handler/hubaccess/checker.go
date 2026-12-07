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

// Package hubaccess answers whether a user may access a hub, for handlers that authorize by hub id.
package hubaccess

import (
	"time"

	"github.com/SENERGY-Platform/platform-connector-lib/security"
)

const maxCacheEntries = 100000

type HubChecker interface {
	ExistsHub(id string, cred security.JwtToken) (exists bool, err error)
}

// Checker asks the device repository whether the user of a token may access a hub. It caches only positive
// results, so that a newly shared or created hub works immediately; a revoked access is noticed after the
// cache duration at the latest.
type Checker struct {
	hubs  HubChecker
	cache *hubCheckCache
	// Now is replaceable for tests.
	Now func() time.Time
}

// NewChecker returns a Checker; a cacheDuration <= 0 disables the cache.
func NewChecker(hubs HubChecker, cacheDuration time.Duration) *Checker {
	return &Checker{
		hubs:  hubs,
		cache: newHubCheckCache(cacheDuration, maxCacheEntries),
		Now:   time.Now,
	}
}

// IsAccessible reports whether the user, whose token is given, may access the hub.
func (this *Checker) IsAccessible(user string, hubId string, token security.JwtToken) (bool, error) {
	// An empty or dot-segment id would make the HEAD request address another resource than a single hub.
	if hubId == "" || hubId == "." || hubId == ".." {
		return false, nil
	}
	key := hubCheckKey{user: user, hubId: hubId}
	if this.cache.has(key, this.Now()) {
		return true, nil
	}
	// ExistsHub reports exists=true together with a transport error, so the error is checked first.
	exists, err := this.hubs.ExistsHub(hubId, token)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	this.cache.add(key, this.Now())
	return true, nil
}
