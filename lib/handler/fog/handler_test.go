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
	"encoding/base64"
	"errors"
	"log"
	"reflect"
	"strings"
	"testing"
	"time"

	platform_connector_lib "github.com/SENERGY-Platform/platform-connector-lib"
	"github.com/SENERGY-Platform/platform-connector-lib/kafka"
	"github.com/SENERGY-Platform/platform-connector-lib/model"
	"github.com/SENERGY-Platform/platform-connector-lib/security"
)

const userId = "5e590c80-7ece-1a0c-9993-ba82aaaaaaaa"
const otherUserId = "63c90a9c-1760-40ff-3bd2-2b9fbbbbbbbb"

type MockProducerProvider struct {
	Producer kafka.ProducerInterface
}

func (this MockProducerProvider) GetProducer(qos platform_connector_lib.Qos) (producer kafka.ProducerInterface, err error) {
	return this.Producer, nil
}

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

func newTestHandler() (*Handler, *KafkaMock) {
	km := &KafkaMock{Published: []KafkaMockMessage{}}
	tokens := mockTokens{
		"user":  testToken(`{"sub":"` + userId + `","realm_access":{"roles":["user"]}}`),
		"admin": testToken(`{"sub":"admin-id","realm_access":{"roles":["user","admin"]}}`),
	}
	return NewHandler(MockProducerProvider{km}, tokens, "fog/"), km
}

func TestNilHandlerIsUnhandled(t *testing.T) {
	var h *Handler
	if result, _ := h.Subscribe("", "user", "fog/analytics/x"); result != Unhandled {
		t.Errorf("subscribe: got %v", result)
	}
	if result, _ := h.Publish("", "user", "fog/analytics/x", nil, 2, 0); result != Unhandled {
		t.Errorf("publish: got %v", result)
	}
}

// A user may subscribe to the fog topics under the own user id only (SNRGY-5208).
func TestSubscribe(t *testing.T) {
	h, _ := newTestHandler()
	cases := []struct {
		user   string
		topic  string
		expect Result
	}{
		{"user", "foo/bar", Unhandled},
		{"user", "somthing/fog/analytics/foo", Unhandled},
		{"user", "fog/analytics/" + userId + "/operator/control/start", Accepted},
		{"user", "fog/analytics/" + userId + "/downstream/operator/#", Accepted},
		{"user", "fog/analytics/" + userId + "/#", Accepted},
		{"user", "fog/analytics/" + otherUserId + "/operator/control/start", Rejected},
		{"user", "fog/analytics/+/operator/control/sync/request", Rejected},
		{"user", "fog/analytics/#", Rejected},
		{"user", "fog/#", Rejected},
		{"user", "fog/analytics/upstream/messages/#", Rejected},
		{"user", "fog/foo", Rejected},
		{"user", "fog/analytics/" + userId, Rejected},
		{"admin", "fog/analytics/+/operator/control/sync/request", Accepted},
		{"admin", "fog/analytics/upstream/messages/#", Accepted},
	}
	for _, tc := range cases {
		t.Run(tc.user+" "+tc.topic, func(t *testing.T) {
			result, err := h.Subscribe("client", tc.user, tc.topic)
			if err != nil {
				t.Errorf("a subscription is rejected without error, got %v", err)
			}
			if result != tc.expect {
				t.Errorf("got %v, want %v", result, tc.expect)
			}
		})
	}
}

func TestPublishOwnAndForeignTopics(t *testing.T) {
	h, km := newTestHandler()
	cases := []struct {
		user   string
		topic  string
		expect Result
		err    error
	}{
		{"user", "foo/bar", Unhandled, nil},
		{"user", "fog/analytics/" + userId + "/operator/control/sync/request", Accepted, nil},
		{"user", "fog/analytics/" + userId + "/upstream/sync/request", Accepted, nil},
		{"user", "fog/analytics/" + otherUserId + "/operator/control/start", Rejected, ErrForeignFogTopic},
		{"user", "fog/foo", Rejected, ErrForeignFogTopic},
		{"user", "fog/analytics/upstream", Rejected, ErrForeignFogTopic},
		{"user", "fog/analytics/upstream/messages", Rejected, ErrForeignFogTopic},
		// no upstream message without the slash after messages; never forwarded to kafka
		{"user", "fog/analytics/upstream/messagesanalytics-foo", Rejected, ErrForeignFogTopic},
		{"admin", "fog/analytics/upstream/messagesanalytics-foo", Accepted, nil},
		{"admin", "fog/analytics/" + otherUserId + "/operator/control/start", Accepted, nil},
	}
	for _, tc := range cases {
		t.Run(tc.user+" "+tc.topic, func(t *testing.T) {
			result, err := h.Publish("client", tc.user, tc.topic, []byte(`{}`), 2, 2)
			if result != tc.expect || !errors.Is(err, tc.err) {
				t.Errorf("got %v (err=%v), want %v (err=%v)", result, err, tc.expect, tc.err)
			}
		})
	}
	if len(km.Published) != 0 {
		t.Errorf("only upstream messages go to kafka, got %v", km.Published)
	}
}

// The upstream relay produces with the rights of the connector, so only operator topics are allowed as target;
// before SNRGY-5208 any user could write to any kafka topic, such as devices.
func TestPublishUpstream(t *testing.T) {
	cases := []struct {
		name     string
		topic    string
		payload  string
		expect   Result
		produced []KafkaMockMessage
	}{
		{"operator topic", "fog/analytics/upstream/messages/analytics-foo", `{"operator_id":"bar"}`, Accepted,
			[]KafkaMockMessage{{Topic: "analytics-foo", Key: "bar", Message: `{"operator_id":"bar"}`}}},
		{"operator name with dots, dashes and underscores", "fog/analytics/upstream/messages/analytics-a.b_c-1", `{"operator_id":"x"}`, Accepted,
			[]KafkaMockMessage{{Topic: "analytics-a.b_c-1", Key: "x", Message: `{"operator_id":"x"}`}}},
		{"platform topic", "fog/analytics/upstream/messages/devices", `{"operator_id":"bar"}`, Rejected, nil},
		{"permission topic", "fog/analytics/upstream/messages/permissions_devices", `{"operator_id":"bar"}`, Rejected, nil},
		{"prefix only", "fog/analytics/upstream/messages/analytics-", `{"operator_id":"bar"}`, Rejected, nil},
		{"more levels", "fog/analytics/upstream/messages/analytics-foo/bar", `{"operator_id":"bar"}`, Rejected, nil},
		{"wildcard", "fog/analytics/upstream/messages/analytics-+", `{"operator_id":"bar"}`, Rejected, nil},
		{"too long", "fog/analytics/upstream/messages/analytics-" + strings.Repeat("a", 240), `{"operator_id":"bar"}`, Rejected, nil},
		{"no json", "fog/analytics/upstream/messages/analytics-foo", ``, Error, nil},
	}
	for _, tc := range cases {
		for _, user := range []string{"user", "admin"} {
			t.Run(user+" "+tc.name, func(t *testing.T) {
				h, km := newTestHandler()
				result, err := h.Publish("client", user, tc.topic, []byte(tc.payload), 2, 0)
				if result != tc.expect {
					t.Errorf("got %v (err=%v), want %v", result, err, tc.expect)
				}
				if tc.expect == Rejected && err == nil {
					t.Error("a rejected publish needs an error for the client notification")
				}
				if !reflect.DeepEqual(km.Published, append([]KafkaMockMessage{}, tc.produced...)) {
					t.Errorf("produced %v, want %v", km.Published, tc.produced)
				}
			})
		}
	}
}

func TestUnknownUserIsAnError(t *testing.T) {
	h, _ := newTestHandler()
	if result, err := h.Subscribe("client", "nobody", "fog/analytics/x/y"); result != Error || err == nil {
		t.Errorf("subscribe: got %v (err=%v)", result, err)
	}
	if result, err := h.Publish("client", "nobody", "fog/analytics/x/y", nil, 2, 0); result != Error || err == nil {
		t.Errorf("publish: got %v (err=%v)", result, err)
	}
}

type KafkaMockMessage struct {
	Topic   string
	Key     string
	Message string
}

type KafkaMock struct {
	Published []KafkaMockMessage
}

func (this *KafkaMock) Produce(topic string, message string) (err error) {
	this.Published = append(this.Published, KafkaMockMessage{
		Topic:   topic,
		Key:     "",
		Message: message,
	})
	return nil
}

func (this *KafkaMock) ProduceWithKey(topic string, message string, key string) (err error) {
	this.Published = append(this.Published, KafkaMockMessage{
		Topic:   topic,
		Key:     key,
		Message: message,
	})
	return nil
}

func (this *KafkaMock) ProduceWithTimestamp(topic string, message string, key string, timestamp time.Time) (err error) {
	this.Published = append(this.Published, KafkaMockMessage{
		Topic:   topic,
		Key:     key,
		Message: message,
	})
	return nil
}

func (this *KafkaMock) Log(logger *log.Logger) {}

func (this *KafkaMock) Close() {}
