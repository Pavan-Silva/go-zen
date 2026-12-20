// Command simple-api is a runnable single-file Zen API example.
package main

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/middleware"
)

const apiPrefix = "/api/v1"

// main starts the example server and blocks until interrupted.
func main() {
	if err := newApp().Run(); err != nil {
		log.Fatal(err)
	}
}

// newApp builds the server with common middleware and CRUD routes.
func newApp() *zen.Engine {
	app := zen.New(":8080", zen.Config{
		ReadTimeout:         15 * time.Second,
		WriteTimeout:        15 * time.Second,
		IdleTimeout:         60 * time.Second,
		ReadHeaderTimeout:   5 * time.Second,
		MaxHeaderBytes:      1 << 20,
		MaxRequestBodyBytes: 1 << 20,
		ShutdownTimeout:     10 * time.Second,
	})

	app.Use(
		middleware.Recover,
		middleware.RequestID(),
		middleware.Logger,
		middleware.SecurityHeaders(),
		middleware.CORS(middleware.CORSConfig{
			AllowedOrigins: []string{"http://localhost:3000"},
			AllowedMethods: []string{
				http.MethodGet,
				http.MethodPost,
				http.MethodPut,
				http.MethodDelete,
				http.MethodOptions,
			},
			AllowedHeaders: []string{"Content-Type", "Accept", "X-Request-ID"},
			ExposeHeaders:  []string{"Location", "X-Request-ID"},
			MaxAge:         3600,
		}),
	)

	app.GET("/healthz", func(c *zen.Ctx) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	store := newUserStore()
	users := userHandlers{store: store}
	api := app.Group(apiPrefix, middleware.Timeout(5*time.Second))
	api.GET("/users", users.list)
	api.POST("/users", users.create)
	api.GET("/users/{id}", users.get)
	api.PUT("/users/{id}", users.update)
	api.DELETE("/users/{id}", users.delete)

	app.OnShutdown(func() {
		log.Println("simple-api: shutdown complete")
	})

	return app
}

type user struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type userPayload struct {
	Name  string `json:"name" validate:"required,min=2,max=80"`
	Email string `json:"email" validate:"required,email,max=254"`
}

type userListResponse struct {
	Users []user `json:"users"`
}

// userStore keeps users in memory for the example.
type userStore struct {
	mu     sync.RWMutex
	nextID uint64
	users  map[string]user
	order  []string
}

func newUserStore() *userStore {
	return &userStore{users: make(map[string]user)}
}

func (s *userStore) list(query string) []user {
	s.mu.RLock()
	defer s.mu.RUnlock()

	query = strings.ToLower(strings.TrimSpace(query))
	users := make([]user, 0, len(s.order))
	for _, id := range s.order {
		u := s.users[id]
		if query == "" ||
			strings.Contains(strings.ToLower(u.Name), query) ||
			strings.Contains(strings.ToLower(u.Email), query) {
			users = append(users, u)
		}
	}
	return users
}

func (s *userStore) get(id string) (user, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	u, ok := s.users[id]
	return u, ok
}

func (s *userStore) create(input userPayload) user {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.nextID++
	now := time.Now().UTC()
	u := user{
		ID:        strconv.FormatUint(s.nextID, 10),
		Name:      input.Name,
		Email:     input.Email,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.users[u.ID] = u
	s.order = append(s.order, u.ID)
	return u
}

func (s *userStore) update(id string, input userPayload) (user, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	u, ok := s.users[id]
	if !ok {
		return user{}, false
	}
	u.Name = input.Name
	u.Email = input.Email
	u.UpdatedAt = time.Now().UTC()
	s.users[id] = u
	return u, true
}

func (s *userStore) delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.users[id]; !ok {
		return false
	}
	delete(s.users, id)
	for i, existingID := range s.order {
		if existingID == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	return true
}

type userHandlers struct {
	store *userStore
}

func (h userHandlers) list(c *zen.Ctx) error {
	return c.JSON(http.StatusOK, userListResponse{Users: h.store.list(c.QueryParam("q"))})
}

func (h userHandlers) get(c *zen.Ctx) error {
	u, ok := h.store.get(c.Param("id"))
	if !ok {
		return zen.NewHTTPError(http.StatusNotFound, "user not found")
	}
	return c.JSON(http.StatusOK, u)
}

func (h userHandlers) create(c *zen.Ctx) error {
	var input userPayload
	if err := c.BindJSON(&input); err != nil {
		return err
	}

	u := h.store.create(input)
	c.Response.Header().Set("Location", apiPrefix+"/users/"+u.ID)
	return c.JSON(http.StatusCreated, u)
}

func (h userHandlers) update(c *zen.Ctx) error {
	var input userPayload
	if err := c.BindJSON(&input); err != nil {
		return err
	}

	u, ok := h.store.update(c.Param("id"), input)
	if !ok {
		return zen.NewHTTPError(http.StatusNotFound, "user not found")
	}
	return c.JSON(http.StatusOK, u)
}

func (h userHandlers) delete(c *zen.Ctx) error {
	if !h.store.delete(c.Param("id")) {
		return zen.NewHTTPError(http.StatusNotFound, "user not found")
	}
	return c.Status(http.StatusNoContent)
}
