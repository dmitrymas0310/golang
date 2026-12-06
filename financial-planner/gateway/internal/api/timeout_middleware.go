package api

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

const DefaultRequestTimeout = 2 * time.Second

// TimeoutMiddleware ограничивает время обработки запроса двумя секундами.
// Обработчик получает дочерний контекст и должен прекращать работу при его отмене.
// Просроченный ответ отбрасывается, поздние Write возвращают http.ErrHandlerTimeout.
func TimeoutMiddleware(next http.Handler) http.Handler {
	return timeoutMiddleware(next, DefaultRequestTimeout)
}

func timeoutMiddleware(next http.Handler, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		if err := ctx.Err(); err != nil {
			writeRequestTimeout(w, err)
			return
		}

		response := &timeoutResponse{
			buffer: bufferedResponse{header: make(http.Header)},
		}
		// Буфер канала позволяет обработчику завершиться и после ответа 504.
		done := make(chan any, 1)
		go func() {
			// Паника должна попасть к внешнему JSONMiddleware, а не завершить процесс.
			defer func() { done <- recover() }()
			next.ServeHTTP(response, r.WithContext(ctx))
		}()

		select {
		case panicValue := <-done:
			if err := ctx.Err(); err != nil {
				response.expire()
				writeRequestTimeout(w, err)
				return
			}
			if panicValue != nil {
				panic(panicValue)
			}
			response.flush(w)
		case <-ctx.Done():
			response.expire()
			writeRequestTimeout(w, ctx.Err())
		}
	})
}

func writeRequestTimeout(w http.ResponseWriter, err error) {
	message := "request timed out"
	if errors.Is(err, context.Canceled) {
		message = "request canceled"
	}
	writeJSON(w, http.StatusGatewayTimeout, errorResponse{Error: message})
}

// Только горутина обработчика изменяет header. Middleware читает его лишь
// после получения done; при таймауте заголовки обработчика не читаются.
type timeoutResponse struct {
	mu      sync.Mutex
	buffer  bufferedResponse
	expired bool
}

func (response *timeoutResponse) Header() http.Header { return response.buffer.Header() }

func (response *timeoutResponse) WriteHeader(status int) {
	response.mu.Lock()
	defer response.mu.Unlock()
	if !response.expired {
		response.buffer.WriteHeader(status)
	}
}

func (response *timeoutResponse) Write(body []byte) (int, error) {
	response.mu.Lock()
	defer response.mu.Unlock()
	if response.expired {
		return 0, http.ErrHandlerTimeout
	}
	return response.buffer.Write(body)
}

func (response *timeoutResponse) expire() {
	response.mu.Lock()
	defer response.mu.Unlock()
	response.expired = true
	response.buffer.body.Reset()
}

func (response *timeoutResponse) flush(w http.ResponseWriter) {
	response.mu.Lock()
	defer response.mu.Unlock()
	for key, values := range response.buffer.header {
		w.Header()[key] = values
	}
	status := response.buffer.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(response.buffer.body.Bytes())
}
