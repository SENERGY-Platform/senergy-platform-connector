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
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	platform_connector_lib "github.com/SENERGY-Platform/platform-connector-lib"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/configuration"
	"github.com/SENERGY-Platform/senergy-platform-connector/test/client"
	"github.com/SENERGY-Platform/senergy-platform-connector/test/server"
	"github.com/SENERGY-Platform/senergy-platform-connector/test/server/mock/auth"
)

// SNRGY-4723: a message on the topic "error" looked the owner up a second time, by passing the
// user id where keycloak expects a user name. That lookup fails for every real user, whose id is
// not its name, so no client error ever reached the user and each one logged "unable to get user id".
func TestClientErrorReachesTheOwnerByUserId(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	wg := &sync.WaitGroup{}
	defer wg.Wait()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	config, err := configuration.LoadConfig("../config.json")
	if err != nil {
		t.Fatal(err)
	}
	config.FatalKafkaError = false
	config.Log = "stdout"
	config.MutedUserNotificationTitles = nil

	notifyCalls := newStringsByKey()
	notifyServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		temp, _ := io.ReadAll(request.Body)
		notifyCalls.Add(request.URL.Path, string(temp))
	}))
	defer notifyServer.Close()
	config.NotificationUrl = notifyServer.URL

	var brokerUrlForClients string
	config, brokerUrlForClients, err = server.New(ctx, wg, config, client.MQTT4)
	if err != nil {
		t.Fatal(err)
	}

	c, err := client.NewWithoutProvisioning(brokerUrlForClients, config.DeviceManagerUrl, config.DeviceRepoUrl, config.AuthEndpoint, auth.DistinctIdUserName, auth.DistinctIdUserName, "", "testname", nil, client.MQTT4, client.OwnerInTopicDefault)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	if err = c.SendClientError("test client error"); err != nil {
		t.Fatal(err)
	}

	waitFor(30*time.Second, func() bool {
		return len(notifyCalls.Get("/notifications")) >= 1
	})
	notifications := notifyCalls.Get("/notifications")
	if len(notifications) != 1 {
		t.Fatalf("expected one notification, got %v", notifications)
	}
	var notification platform_connector_lib.Notification
	if err = json.Unmarshal([]byte(notifications[0]), &notification); err != nil {
		t.Fatal(err)
	}
	if notification.UserId != auth.DistinctIdUserId || notification.Title != "Client-Error" {
		t.Errorf("expected a Client-Error for %v, got %#v", auth.DistinctIdUserId, notification)
	}
}
