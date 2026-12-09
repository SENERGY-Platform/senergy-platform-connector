/*
 * Copyright (c) 2026 InfAI (CC SES)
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

package lib

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestDrainThenStopFinishesRequestsInFlightBeforeStopping(t *testing.T) {
	var stopped atomic.Bool
	handlerStarted := make(chan struct{})
	stoppedWhenHandlerFinished := make(chan bool, 1)

	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(handlerStarted)
		time.Sleep(200 * time.Millisecond)
		stoppedWhenHandlerFinished <- stopped.Load()
		_, _ = io.WriteString(w, "ok")
	})}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()

	shutdownSignal, signal := context.WithCancel(context.Background())
	done := drainThenStop(shutdownSignal, server, 5*time.Second, func() { stopped.Store(true) }, slog.New(slog.DiscardHandler))

	response := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + listener.Addr().String())
		if err == nil {
			resp.Body.Close()
		}
		response <- err
	}()

	<-handlerStarted
	signal()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not finish")
	}
	if <-stoppedWhenHandlerFinished {
		t.Error("connections were stopped while a webhook was still in flight")
	}
	if !stopped.Load() {
		t.Error("connections were not stopped after the drain")
	}
	if err := <-response; err != nil {
		t.Errorf("request in flight failed: %v", err)
	}
}
