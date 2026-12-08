/*
 * Copyright 2021 InfAI (CC SES)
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
	"errors"
	"fmt"
	"strings"
	"time"

	platform_connector_lib "github.com/SENERGY-Platform/platform-connector-lib"
	"github.com/SENERGY-Platform/platform-connector-lib/model"
	"github.com/SENERGY-Platform/platform-connector-lib/security"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/configuration"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/accesscheck"
)

type TokenProvider interface {
	GetCachedUserToken(username string, remoteInfo model.RemoteInfo) (token security.JwtToken, err error)
}

type HubAccess interface {
	IsAccessible(user string, hubId string, token security.JwtToken) (bool, error)
}

func NewFromConfig(config configuration.Config, connector *platform_connector_lib.Connector) (*Handler, error) {
	cacheDuration, err := time.ParseDuration(config.ProcessHubCheckCacheDuration)
	if err != nil {
		return nil, fmt.Errorf("invalid ProcessHubCheckCacheDuration: %w", err)
	}
	return New(connector.Security(), accesscheck.NewChecker(connector.Iot().ExistsHub, cacheDuration)), nil
}

func New(tokens TokenProvider, hubs HubAccess) *Handler {
	return &Handler{tokens: tokens, hubs: hubs}
}

type Handler struct {
	tokens TokenProvider
	hubs   HubAccess
}

func (this *Handler) Subscribe(clientId string, user string, topic string) (result handler.Result, err error) {
	return this.checkTopicAccess(user, topic)
}

func (this *Handler) Publish(clientId string, user string, topic string, payload []byte, qos int, size float64) (result handler.Result, err error) {
	return this.checkTopicAccess(user, topic)
}

// checkTopicAccess allows processes/{hubId}/... to admins and to users with access to the hub. The client id
// plays no part: a client chooses it freely (SNRGY-5210).
func (this *Handler) checkTopicAccess(user string, topic string) (result handler.Result, err error) {
	if !strings.HasPrefix(topic, "processes/") {
		return handler.Unhandled, nil
	}
	token, err := this.tokens.GetCachedUserToken(user, model.RemoteInfo{})
	if err != nil {
		return handler.Error, err
	}
	admin, err := isAdmin(token)
	if err != nil {
		return handler.Error, err
	}
	if admin {
		return handler.Accepted, nil
	}
	hubId, err := parseTopic(topic)
	if err != nil {
		return handler.Rejected, err
	}

	if hubId == "+" || hubId == "#" {
		return handler.Rejected, NonAdminRequestToPlaceholderTopicError //admins may access these topic but those are already accepted for everything
	}
	accessible, err := this.hubs.IsAccessible(user, hubId, token)
	if err != nil {
		return handler.Error, err
	}
	if !accessible {
		return handler.Rejected, HubAccessDeniedError
	}
	return handler.Accepted, nil
}

var MissingHubIdInTopicError = errors.New("missing hub id in topic")
var NonAdminRequestToPlaceholderTopicError = errors.New("non admin request to placeholder topic of processes")
var HubAccessDeniedError = errors.New("access to hub denied")

func parseTopic(topic string) (hubId string, err error) {
	parts := strings.Split(topic, "/")
	if len(parts) < 2 {
		return "", MissingHubIdInTopicError
	}
	return parts[1], nil
}

func isAdmin(token security.JwtToken) (bool, error) {
	jwt, err := token.GetPayload()
	if err != nil {
		return false, err
	}
	for _, role := range jwt.RealmAccess.Roles {
		if role == "admin" {
			return true, nil
		}
	}
	return false, nil
}
