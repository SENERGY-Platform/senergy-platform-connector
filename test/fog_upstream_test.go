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

package test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SENERGY-Platform/platform-connector-lib/kafka"
	"github.com/SENERGY-Platform/platform-connector-lib/security"
	"github.com/SENERGY-Platform/senergy-platform-connector/test/client"
	"github.com/SENERGY-Platform/senergy-platform-connector/test/server"
	paho "github.com/eclipse/paho.mqtt.golang"
)

// permissionsMock answers the permissions-v2 check route GET /check/<topic>/<id>: the pipeline
// "pipeline-of-<user id>" is accessible for that user with the right x, every other pipeline for nobody.
func permissionsMock(t *testing.T, calls *atomic.Int64) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if r.Method != http.MethodGet || len(parts) != 3 || parts[0] != "check" {
			http.Error(w, "unexpected request "+r.Method+" "+r.URL.Path, http.StatusNotFound)
			return
		}
		calls.Add(1)
		payload, err := security.JwtToken(r.Header.Get("Authorization")).GetPayload()
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		access := parts[1] == "analytics-pipelines" &&
			parts[2] == "pipeline-of-"+payload.UserId &&
			strings.Contains(r.URL.Query().Get("permissions"), "x")
		_ = json.NewEncoder(w).Encode(access)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A user may feed operator results of an own pipeline only (SNRGY-5214), checked through the broker with a
// user without admin role; only an allowed access is cached.
func TestFogUpstreamPipelineCheck(t *testing.T) {
	wg := &sync.WaitGroup{}
	defer wg.Wait()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	checks := &atomic.Int64{}
	config, err := createConf("password")
	if err != nil {
		t.Fatal(err)
	}
	config.PermissionsV2Url = permissionsMock(t, checks).URL
	config, brokerUrlForClients, err := server.New(ctx, wg, config, client.MQTT4)
	if err != nil {
		t.Fatal(err)
	}

	consumed := &collector{}
	err = kafka.NewConsumer(ctx, kafka.ConsumerConfig{
		KafkaUrl:  config.KafkaUrl,
		GroupId:   "test_client",
		Topic:     "analytics-pipelinecheck",
		MinBytes:  1000,
		MaxBytes:  1000000,
		MaxWait:   100 * time.Millisecond,
		InitTopic: true,
	}, func(topic string, msg []byte, _ time.Time) error {
		consumed.Add(msg)
		return nil
	}, func(err error) {
		if ctx.Err() != nil {
			return
		}
		t.Error(err)
	})
	if err != nil {
		t.Fatal(err)
	}

	// "user" has no admin role in the auth mock; its user id is "user"
	c := paho.NewClient(paho.NewClientOptions().AddBroker(brokerUrlForClients).SetClientID("fog-upstream-test").
		SetUsername("user").SetPassword("user").SetCleanSession(true))
	token := c.Connect()
	if !token.WaitTimeout(10*time.Second) || token.Error() != nil {
		t.Fatal("connect", token.Error())
	}
	defer c.Disconnect(100)

	const topic = "fog/analytics/upstream/messages/analytics-pipelinecheck"
	own1 := `{"pipeline_id":"pipeline-of-user","operator_id":"op","analytics":{"n":1}}`
	foreign := `{"pipeline_id":"pipeline-of-someone-else","operator_id":"op","analytics":{"n":2}}`
	own2 := `{"pipeline_id":"pipeline-of-user","operator_id":"op","analytics":{"n":3}}`
	for _, payload := range []string{own1, foreign, own2} {
		token = c.Publish(topic, 1, false, payload)
		if !token.WaitTimeout(10*time.Second) || token.Error() != nil {
			t.Fatal("publish", token.Error())
		}
	}

	waitFor(60*time.Second, func() bool { return consumed.Len() >= 2 })
	time.Sleep(settleTime)

	got := []string{}
	for _, msg := range consumed.Get() {
		got = append(got, string(msg))
	}
	if !slices.Equal(got, []string{own1, own2}) {
		t.Errorf("expected only the results of the own pipeline, got %v", got)
	}
	// own pipeline once (then cached), foreign pipeline once
	if n := checks.Load(); n != 2 {
		t.Errorf("expected 2 permission checks, got %v", n)
	}
}
