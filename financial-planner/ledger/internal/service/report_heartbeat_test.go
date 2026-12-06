package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type heartbeatLogCapture struct {
	messages atomic.Int64
	stopped  atomic.Int64
	canceled atomic.Int64
}

func (capture *heartbeatLogCapture) Write(message []byte) (int, error) {
	capture.messages.Add(int64(strings.Count(string(message), "report calculation in progress")))
	capture.stopped.Add(int64(strings.Count(string(message), "report heartbeat stopped:")))
	capture.canceled.Add(int64(strings.Count(string(message), "report calculation canceled via ctx.Done():")))
	return len(message), nil
}

// Эти тесты не параллельны: они временно перехватывают стандартный логгер.
// Счётчик безопасен и при записи горутиной heartbeat, и при чтении тестом.
func captureHeartbeatLogs(t *testing.T) *heartbeatLogCapture {
	t.Helper()
	previous := log.Writer()
	output := &heartbeatLogCapture{}
	log.SetOutput(output)
	t.Cleanup(func() { log.SetOutput(previous) })
	return output
}

func heartbeatCount(output *heartbeatLogCapture) int {
	return int(output.messages.Load())
}

type heartbeatRepository struct {
	mode    string
	release <-chan struct{}
	err     error
}

func (r heartbeatRepository) Categories(ctx context.Context, _, _ string) ([]string, error) {
	if r.mode == "category error" {
		select {
		case <-r.release:
			return nil, r.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return []string{"Food"}, nil
}

func (r heartbeatRepository) SumByCategory(ctx context.Context, _, _, _ string) (float64, error) {
	select {
	case <-r.release:
		if r.mode == "worker error" {
			return 0, r.err
		}
		return 12.5, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

type heartbeatCache struct{ hit bool }

func (c heartbeatCache) Get(context.Context, string) ([]byte, bool, error) {
	if c.hit {
		return []byte(`[{"category":"Food","total":12.5}]`), true, nil
	}
	return nil, false, nil
}

func (heartbeatCache) Set(context.Context, string, []byte, time.Duration) error { return nil }

func TestReportHeartbeatLifecycle(t *testing.T) {
	for _, mode := range []string{"success", "category error", "worker error", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			output := captureHeartbeatLogs(t)
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				release := make(chan struct{})
				storageErr := errors.New("report storage failed")
				application := NewReportService(heartbeatRepository{mode: mode, release: release, err: storageErr}, heartbeatCache{})
				result := make(chan error, 1)
				go func() {
					_, err := application.GetReportSummary(ctx, "2026-01-01", "2026-01-31")
					result <- err
				}()
				synctest.Wait()
				if heartbeatCount(output) != 0 {
					t.Fatal("heartbeat logged before its first interval")
				}
				time.Sleep(reportHeartbeatInterval)
				synctest.Wait()
				if heartbeatCount(output) != 1 {
					t.Fatalf("heartbeat count = %d, want 1", heartbeatCount(output))
				}
				time.Sleep(reportHeartbeatInterval)
				synctest.Wait()
				if heartbeatCount(output) != 2 {
					t.Fatal("heartbeat did not repeat while calculation was running")
				}
				var wantErr error
				if mode == "canceled" {
					wantErr = context.Canceled
					cancel()
				} else {
					if mode != "success" {
						wantErr = storageErr
					}
					close(release)
				}
				synctest.Wait()
				select {
				case err := <-result:
					if !errors.Is(err, wantErr) {
						t.Fatalf("report error = %v, want %v", err, wantErr)
					}
				default:
					t.Fatal("calculation did not finish")
				}
				wantCancellationLogs := int64(0)
				if mode == "canceled" {
					wantCancellationLogs = 1
				}
				if output.stopped.Load() != wantCancellationLogs || output.canceled.Load() != wantCancellationLogs {
					t.Fatalf("cancellation logs: heartbeat stops = %d, calculations canceled = %d, want %d each", output.stopped.Load(), output.canceled.Load(), wantCancellationLogs)
				}
				count := heartbeatCount(output)
				time.Sleep(3 * reportHeartbeatInterval)
				synctest.Wait()
				if heartbeatCount(output) != count {
					t.Fatal("heartbeat continued after calculation returned")
				}
			})
		})
	}
}

func TestHeartbeatStopsOnParentCancellation(t *testing.T) {
	output := captureHeartbeatLogs(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		stop := startReportHeartbeat(ctx)
		defer stop()
		synctest.Wait()
		time.Sleep(reportHeartbeatInterval)
		synctest.Wait()
		if heartbeatCount(output) != 1 {
			t.Fatal("heartbeat did not start")
		}
		cancel()
		synctest.Wait()
		time.Sleep(3 * reportHeartbeatInterval)
		synctest.Wait()
		if heartbeatCount(output) != 1 {
			t.Fatal("heartbeat did not stop on parent cancellation")
		}
		if output.stopped.Load() != 1 {
			t.Fatalf("heartbeat stop logs = %d, want 1", output.stopped.Load())
		}
		// Остановка после автоматического завершения также должна быть безопасна.
		stop()
		stop()
	})
}

func TestFastReportHasNoHeartbeat(t *testing.T) {
	for _, cacheHit := range []bool{false, true} {
		t.Run(map[bool]string{false: "fast calculation", true: "cache hit"}[cacheHit], func(t *testing.T) {
			output := captureHeartbeatLogs(t)
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				close(release)
				application := NewReportService(heartbeatRepository{release: release}, heartbeatCache{hit: cacheHit})
				if _, err := application.GetReportSummary(context.Background(), "2026-01-01", "2026-01-31"); err != nil {
					t.Fatal(err)
				}
				time.Sleep(3 * reportHeartbeatInterval)
				synctest.Wait()
				if heartbeatCount(output) != 0 {
					t.Fatal("fast or cached report produced heartbeat messages")
				}
			})
		})
	}
}
