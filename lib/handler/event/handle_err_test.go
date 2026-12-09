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

package event

import (
	"errors"
	"fmt"
	"testing"

	platform_connector_lib "github.com/SENERGY-Platform/platform-connector-lib"
	"github.com/SENERGY-Platform/platform-connector-lib/msgvalidation"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/configuration"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler"
)

func TestHandleErrValidationErrors(t *testing.T) {
	info := platform_connector_lib.HandledDeviceInfo{DeviceId: "d", DeviceTypeId: "dt", ServiceIds: []string{"s"}}
	validationErrors := []error{
		msgvalidation.ErrUnexpectedField,
		msgvalidation.ErrMissingField,
		msgvalidation.ErrUnexpectedType,
		msgvalidation.ErrStructureWildcard,
	}
	for _, sentinel := range validationErrors {
		err := fmt.Errorf("invalid message: %w", fmt.Errorf("map: %w", sentinel))
		t.Run(sentinel.Error()+" is dropped", func(t *testing.T) {
			h := &Handler{config: &configuration.ConfigStruct{MqttErrorOnEventValidationError: false}}
			result, resultErr := h.handleErr(err, 1, "user", info)
			if result != handler.Accepted || resultErr != nil {
				t.Error(result, resultErr)
			}
		})
		t.Run(sentinel.Error()+" is an error when configured", func(t *testing.T) {
			h := &Handler{config: &configuration.ConfigStruct{MqttErrorOnEventValidationError: true}}
			result, resultErr := h.handleErr(err, 1, "user", info)
			if result != handler.Error || !errors.Is(resultErr, sentinel) {
				t.Error(result, resultErr)
			}
		})
	}
	t.Run("other errors stay errors", func(t *testing.T) {
		h := &Handler{config: &configuration.ConfigStruct{MqttErrorOnEventValidationError: false}}
		other := errors.New("other")
		result, resultErr := h.handleErr(other, 1, "user", info)
		if result != handler.Error || !errors.Is(resultErr, other) {
			t.Error(result, resultErr)
		}
	})
}
