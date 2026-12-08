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

package fog

import (
	"context"
	"errors"
	"fmt"
	"time"

	permv2 "github.com/SENERGY-Platform/permissions-v2/pkg/client"
	permv2model "github.com/SENERGY-Platform/permissions-v2/pkg/model"
	platform_connector_lib "github.com/SENERGY-Platform/platform-connector-lib"
	"github.com/SENERGY-Platform/platform-connector-lib/security"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/configuration"
	"github.com/SENERGY-Platform/senergy-platform-connector/lib/handler/accesscheck"
)

// PipelineTopic is the permissions-v2 topic of analytics pipelines, as analytics-pipeline registers them
const PipelineTopic = "analytics-pipelines"

// pipelineCheckTimeout bounds a permissions-v2 request; the permissions-v2 client uses http.DefaultClient,
// which has no timeout, and a hanging check would hold the publish webhook
const pipelineCheckTimeout = 5 * time.Second

type PermissionChecker interface {
	CheckPermissionContext(ctx context.Context, token string, topicId string, id string, permissions ...permv2.Permission) (access bool, err error, code int)
}

func NewFromConfig(config configuration.Config, connector *platform_connector_lib.Connector) (*Handler, error) {
	pipelines, err := NewPipelineAccess(permv2.New(config.PermissionsV2Url), config.FogPipelinePermission, config.FogPipelineCheckCacheDuration)
	if err != nil {
		return nil, err
	}
	return NewHandler(connector, connector.Security(), pipelines, config.FogHandlerTopicPrefix), nil
}

// NewPipelineAccess checks the right permission (one or more of r, w, x, a) on a pipeline in permissions-v2 and
// caches positive results for cacheDuration.
func NewPipelineAccess(permissions PermissionChecker, permission string, cacheDuration string) (*accesscheck.Checker, error) {
	required, err := permv2model.PermissionListFromString(permission)
	if err != nil {
		return nil, fmt.Errorf("invalid FogPipelinePermission: %w", err)
	}
	if len(required) == 0 {
		return nil, errors.New("invalid FogPipelinePermission: empty")
	}
	duration, err := time.ParseDuration(cacheDuration)
	if err != nil {
		return nil, fmt.Errorf("invalid FogPipelineCheckCacheDuration: %w", err)
	}
	return accesscheck.NewChecker(func(pipelineId string, token security.JwtToken) (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), pipelineCheckTimeout)
		defer cancel()
		access, err, _ := permissions.CheckPermissionContext(ctx, string(token), PipelineTopic, pipelineId, required...)
		return access, err
	}, duration), nil
}
