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

// Package accesscheck answers whether a user may access a resource, such as a hub or an analytics pipeline,
// for handlers that authorize by resource id.
package accesscheck

import (
	"time"

	"github.com/SENERGY-Platform/platform-connector-lib/security"
)

const maxCacheEntries = 100000

// CheckFunc asks the service that owns the resource whether the user of the token may access the resource.
// It reports a denial as false without error; an error means the check could not be made.
type CheckFunc func(id string, token security.JwtToken) (accessible bool, err error)

// Checker caches only positive results of its CheckFunc, so that a newly shared or created resource works
// immediately; a revoked access is noticed after the cache duration at the latest.
type Checker struct {
	check CheckFunc
	cache *checkCache
	// Now is replaceable for tests.
	Now func() time.Time
}

// NewChecker returns a Checker; a cacheDuration <= 0 disables the cache.
func NewChecker(check CheckFunc, cacheDuration time.Duration) *Checker {
	return &Checker{
		check: check,
		cache: newCheckCache(cacheDuration, maxCacheEntries),
		Now:   time.Now,
	}
}

// IsAccessible reports whether the user, whose token is given, may access the resource.
func (this *Checker) IsAccessible(user string, id string, token security.JwtToken) (bool, error) {
	// An empty or dot-segment id would make the request address another resource than a single one.
	if id == "" || id == "." || id == ".." {
		return false, nil
	}
	key := checkKey{user: user, id: id}
	if this.cache.has(key, this.Now()) {
		return true, nil
	}
	// The hub check reports exists=true together with a transport error, so the error is checked first.
	accessible, err := this.check(id, token)
	if err != nil {
		return false, err
	}
	if !accessible {
		return false, nil
	}
	this.cache.add(key, this.Now())
	return true, nil
}
