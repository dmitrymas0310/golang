package service

import (
	"context"
	"log"
	"time"
)

const reportHeartbeatInterval = 400 * time.Millisecond

// startReportHeartbeat возвращает остановку с ожиданием завершения горутины.
// Контекст heartbeat — дочерний: остановка не отменяет сам расчёт.
func startReportHeartbeat(ctx context.Context) func() {
	heartbeatCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(reportHeartbeatInterval)
		defer func() {
			ticker.Stop()
			if err := ctx.Err(); err != nil {
				log.Printf("report heartbeat stopped: %v", err)
			}
		}()
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				// Не выводим новый heartbeat, если тик и отмена стали готовы вместе.
				if heartbeatCtx.Err() != nil {
					return
				}
				log.Print("report calculation in progress")
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
