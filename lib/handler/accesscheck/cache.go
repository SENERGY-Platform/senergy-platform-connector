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
	"sync"
	"time"
)

type checkKey struct {
	user string
	id   string
}

// checkCache remembers positive access checks until their expiry; it never holds more than maxEntries.
type checkCache struct {
	mux        sync.Mutex
	duration   time.Duration
	maxEntries int
	expiry     map[checkKey]time.Time
	nextPrune  time.Time
}

func newCheckCache(duration time.Duration, maxEntries int) *checkCache {
	return &checkCache{
		duration:   duration,
		maxEntries: maxEntries,
		expiry:     map[checkKey]time.Time{},
	}
}

func (this *checkCache) has(key checkKey, now time.Time) bool {
	if this.duration <= 0 {
		return false
	}
	this.mux.Lock()
	defer this.mux.Unlock()
	expiry, ok := this.expiry[key]
	return ok && now.Before(expiry)
}

func (this *checkCache) add(key checkKey, now time.Time) {
	if this.duration <= 0 {
		return
	}
	this.mux.Lock()
	defer this.mux.Unlock()
	// pruning at most once per duration keeps add amortized O(1)
	if !now.Before(this.nextPrune) {
		for k, expiry := range this.expiry {
			if !now.Before(expiry) {
				delete(this.expiry, k)
			}
		}
		this.nextPrune = now.Add(this.duration)
	}
	if _, exists := this.expiry[key]; !exists && len(this.expiry) >= this.maxEntries {
		clear(this.expiry)
	}
	this.expiry[key] = now.Add(this.duration)
}
