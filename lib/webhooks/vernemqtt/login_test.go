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

package vernemqtt

import (
	"testing"

	"github.com/SENERGY-Platform/senergy-platform-connector/lib/configuration"
)

// The client id of the connector is no secret: on the plain tcp listener, where no client certificate
// authenticates the username, a login with it would grant access to every topic. The admin login therefore
// has to present the client secret regardless of the auth method (SNRGY-5209).
func TestAdminLogin(t *testing.T) {
	for _, authMethod := range []string{"certificate", "password"} {
		t.Run(authMethod, func(t *testing.T) {
			cases := []struct {
				name     string
				password string
				wantOk   bool
			}{
				{"client secret is accepted", "secret", true},
				{"wrong password is refused", "wrong", false},
				{"empty password is refused", "", false},
				{"prefix of the client secret is refused", "sec", false},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					env := newTokenLoginEnv(t)
					env.config.MqttAuthMethod = authMethod
					result := callLogin(env, env.certs, LoginWebhookMsg{
						Username:     env.config.AuthClientId,
						Password:     tc.password,
						ClientId:     "connector_1",
						CleanSession: true,
					})
					if isOk(result) != tc.wantOk {
						t.Errorf("accepted = %v, want %v; result: %v", isOk(result), tc.wantOk, result)
					}
				})
			}
		})
	}
}

func TestIsAdminLogin(t *testing.T) {
	cases := []struct {
		name     string
		clientId string
		username string
		want     bool
	}{
		{"client id is admin", "connector", "connector", true},
		{"other username is no admin", "connector", "user", false},
		{"empty username is no admin", "connector", "", false},
		{"empty client id names no admin", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := &configuration.ConfigStruct{AuthClientId: tc.clientId}
			if got := isAdminLogin(config, tc.username); got != tc.want {
				t.Errorf("isAdminLogin(%q) with AuthClientId %q = %v, want %v", tc.username, tc.clientId, got, tc.want)
			}
		})
	}
}

func TestIsAdminPassword(t *testing.T) {
	cases := []struct {
		name     string
		secret   string
		password string
		want     bool
	}{
		{"client secret matches", "secret", "secret", true},
		{"wrong password", "secret", "wrong", false},
		{"longer password", "secret", "secret2", false},
		{"empty client secret accepts no empty password", "", "", false},
		{"empty client secret accepts no password", "", "secret", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := &configuration.ConfigStruct{AuthClientSecret: tc.secret}
			if got := isAdminPassword(config, tc.password); got != tc.want {
				t.Errorf("isAdminPassword = %v, want %v", got, tc.want)
			}
		})
	}
}
