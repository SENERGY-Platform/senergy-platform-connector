/*
 * Copyright 2020 InfAI (CC SES)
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

package fog

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"

	"github.com/SENERGY-Platform/analytics-fog-lib/lib/cloud"
	analyticsFogUpstreamLib "github.com/SENERGY-Platform/analytics-fog-lib/lib/upstream"
	platform_connector_lib "github.com/SENERGY-Platform/platform-connector-lib"
	"github.com/SENERGY-Platform/platform-connector-lib/kafka"
	"github.com/SENERGY-Platform/platform-connector-lib/model"
	"github.com/SENERGY-Platform/platform-connector-lib/security"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler"
)

type ProducerProvider interface {
	GetProducer(qos platform_connector_lib.Qos) (producer kafka.ProducerInterface, err error)
}

type TokenProvider interface {
	GetCachedUserToken(username string, remoteInfo model.RemoteInfo) (token security.JwtToken, err error)
}

func NewHandler(producerProvider ProducerProvider, tokens TokenProvider, fogTopicPrefix string) *Handler {
	return &Handler{
		producerProvider: producerProvider,
		tokens:           tokens,
		fogTopicPrefix:   fogTopicPrefix,
	}
}

// Handler authorizes the fog topics (SNRGY-5208). Admins, such as the analytics-flow-engine, may use every fog
// topic. A user may use fog/analytics/<own user id>/..., and may publish operator results to
// fog/analytics/upstream/messages/analytics-<operator name>, which the handler forwards to the kafka topic
// analytics-<operator name>. Every other fog topic is refused.
type Handler struct {
	producerProvider ProducerProvider
	tokens           TokenProvider
	fogTopicPrefix   string
}

type Result = handler.Result

const (
	Unhandled Result = handler.Unhandled
	Accepted         = handler.Accepted
	Rejected         = handler.Rejected
	Error            = handler.Error
)

var ErrForeignFogTopic = errors.New("fog topic is not accessible by the user")
var ErrInvalidUpstreamTarget = errors.New("upstream target is no analytics operator topic")

// upstreamTarget is the kafka topic of an operator result: analytics-<operator name> in the legal characters of
// kafka topic names, at most 249 of them
var upstreamTarget = regexp.MustCompile(`^` + regexp.QuoteMeta(cloud.CloudAnalyticsKafkaTopicPrefix) + `[A-Za-z0-9._-]{1,239}$`)

// Subscribe rejects without error; HandleTopicSubscribe would turn a non-nil error into handler.Error and
// abort the whole subscription.
func (this *Handler) Subscribe(clientId string, user string, topic string) (result Result, err error) {
	if this == nil {
		return Unhandled, nil
	}
	if !strings.HasPrefix(topic, this.fogTopicPrefix) {
		return Unhandled, nil
	}
	userId, admin, err := this.identify(user)
	if err != nil {
		return Error, err
	}
	if admin || isUserTopic(topic, userId) {
		return Accepted, nil
	}
	return Rejected, nil
}

func (this *Handler) Publish(clientId string, user string, topic string, payload []byte, qos int, size float64) (result handler.Result, err error) {
	if this == nil {
		return Unhandled, nil
	}
	if !strings.HasPrefix(topic, this.fogTopicPrefix) {
		return Unhandled, nil
	}
	if target, ok := strings.CutPrefix(topic, analyticsFogUpstreamLib.CloudUpstreamTopic+"/"); ok {
		return this.forwardUpstream(target, payload, qos)
	}
	userId, admin, err := this.identify(user)
	if err != nil {
		return Error, err
	}
	if admin || isUserTopic(topic, userId) {
		return Accepted, nil
	}
	return Rejected, ErrForeignFogTopic
}

// forwardUpstream produces an operator result to its kafka topic. The target is checked for every publisher,
// because the handler produces with the rights of the connector.
func (this *Handler) forwardUpstream(target string, payload []byte, qos int) (Result, error) {
	if !upstreamTarget.MatchString(target) {
		return Rejected, fmt.Errorf("%w: %q", ErrInvalidUpstreamTarget, target)
	}
	key, err := this.getKey(payload)
	if err != nil {
		return Error, fmt.Errorf("unsupported message format: %w", err)
	}
	producer, err := this.producerProvider.GetProducer(platform_connector_lib.Qos(qos))
	if err != nil {
		return Error, err
	}
	log.Printf("Try to publish to: %s", target)
	err = producer.ProduceWithKey(target, string(payload), key)
	if err != nil {
		return Error, err
	}
	return Accepted, nil
}

// isUserTopic reports whether the topic lies under fog/analytics/<userId>/. A wildcard in the user level never
// matches, because a user id contains neither + nor #.
func isUserTopic(topic string, userId string) bool {
	return userId != "" && strings.HasPrefix(topic, cloud.CloudAnalyticsMQTTTopicPrefix+userId+"/")
}

func (this *Handler) identify(user string) (userId string, admin bool, err error) {
	token, err := this.tokens.GetCachedUserToken(user, model.RemoteInfo{})
	if err != nil {
		return "", false, err
	}
	payload, err := token.GetPayload()
	if err != nil {
		return "", false, err
	}
	return payload.UserId, slices.Contains(payload.RealmAccess.Roles, "admin"), nil
}

type KeyWrapper struct {
	Key string `json:"operator_id"`
}

func (this *Handler) getKey(payload []byte) (string, error) {
	wrapper := KeyWrapper{}
	err := json.Unmarshal(payload, &wrapper)
	return wrapper.Key, err
}
