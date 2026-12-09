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

package configuration

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

func TestHandleEnvironmentVarsSetsKafkaTopicSettings(t *testing.T) {
	t.Setenv("KAFKA_REPLICATION_FACTOR", "2")
	t.Setenv("KAFKA_TOPIC_CONFIGS", `{"urn_infai_ses_service_":[{"ConfigName":"retention.ms","ConfigValue":"604800000"}]}`)

	config := &ConfigStruct{KafkaReplicationFactor: 1}
	HandleEnvironmentVars(config)

	if config.KafkaReplicationFactor != 2 {
		t.Fatalf("replication factor not applied: %d", config.KafkaReplicationFactor)
	}
	entries := config.KafkaTopicConfigs["urn_infai_ses_service_"]
	if len(entries) != 1 || entries[0].ConfigName != "retention.ms" || entries[0].ConfigValue != "604800000" {
		t.Fatalf("topic configs not applied: %#v", config.KafkaTopicConfigs)
	}
}

func TestShippedConfigKeepsRunningOnKafkaErrors(t *testing.T) {
	t.Setenv("FATAL_KAFKA_ERROR", "")
	config, err := LoadConfig("../../config.json")
	if err != nil {
		t.Fatalf("the shipped config.json must load: %v", err)
	}
	// one partition without a leader must not end the connection of every client (SNRGY-4698)
	if config.FatalKafkaError {
		t.Fatal("FatalKafkaError: expected the shipped config to keep running on a failed kafka write")
	}
}

// The VerneMQ management API url carries the API key; the environment routine must set it without logging it.
func TestHandleEnvironmentVarsDoesNotLogVmqAdminApiUrl(t *testing.T) {
	const apiUrl = "http://test-api-key@vernemq:8888"
	t.Setenv("VMQ_ADMIN_API_URL", apiUrl)
	t.Setenv("DISCONNECT_COMMAND_DELAY", "1s")

	buf := &bytes.Buffer{}
	original := log.Writer()
	log.SetOutput(buf)
	config := &ConfigStruct{}
	HandleEnvironmentVars(config)
	log.SetOutput(original)

	if config.VmqAdminApiUrl != apiUrl {
		t.Fatalf("VmqAdminApiUrl not applied: %q", config.VmqAdminApiUrl)
	}
	out := buf.String()
	if !strings.Contains(out, "DISCONNECT_COMMAND_DELAY") {
		t.Fatalf("expected the log to show a field without the secret tag, got %q", out)
	}
	if strings.Contains(out, "test-api-key") {
		t.Fatalf("the log shows the API key: %q", out)
	}
}

func TestHandleEnvironmentVarsSetsAuthAssertionKeys(t *testing.T) {
	const keys = "assertion-keys-placeholder"
	t.Setenv("AUTH_ASSERTION_KEYS", keys)

	config := &ConfigStruct{}
	HandleEnvironmentVars(config)

	if config.AuthAssertionKeys != keys {
		t.Fatalf("AuthAssertionKeys not applied from AUTH_ASSERTION_KEYS: %q", config.AuthAssertionKeys)
	}
}
