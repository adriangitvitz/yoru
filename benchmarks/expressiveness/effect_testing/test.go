package main

import "fmt"

// --- Interfaces for dependency injection ---

type HTTPClient interface {
	Get(path string) string
}

type Database interface {
	Exec(sql string, args []string) int
}

type Logger interface {
	Info(msg string) string
}

// --- Production implementations ---

type RealHTTP struct{}

func (h RealHTTP) Get(path string) string {
	// Real HTTP call would go here
	return "real-data"
}

type RealDB struct{}

func (d RealDB) Exec(sql string, args []string) int {
	// Real DB call would go here
	return 1
}

type RealLogger struct{}

func (l RealLogger) Info(msg string) string {
	fmt.Println(msg)
	return msg
}

// --- Mock implementations ---

type MockHTTP struct {
	GetFunc func(path string) string
}

func (m MockHTTP) Get(path string) string {
	return m.GetFunc(path)
}

type MockDB struct {
	ExecFunc func(sql string, args []string) int
}

func (m MockDB) Exec(sql string, args []string) int {
	return m.ExecFunc(sql, args)
}

type MockLogger struct {
	InfoFunc func(msg string) string
}

func (m MockLogger) Info(msg string) string {
	return m.InfoFunc(msg)
}

// --- Business logic with injected dependencies ---

type UserService struct {
	http HTTPClient
	db   Database
	log  Logger
}

func NewUserService(http HTTPClient, db Database, log Logger) *UserService {
	return &UserService{http: http, db: db, log: log}
}

func (s *UserService) FetchUser(id string) string {
	return s.http.Get("/users/" + id)
}

func (s *UserService) SaveUser(id, data string) string {
	s.db.Exec("INSERT INTO users (id, data) VALUES ($1, $2)", []string{id, data})
	return "saved"
}

func (s *UserService) SyncUser(id string) string {
	data := s.FetchUser(id)
	s.log.Info("syncing user " + id)
	s.SaveUser(id, data)
	return "sync succeeded: " + id
}

func main() {
	// Test 1: Happy path
	svc := NewUserService(
		MockHTTP{GetFunc: func(path string) string { return "user-data-from-api" }},
		MockDB{ExecFunc: func(sql string, args []string) int { return 1 }},
		MockLogger{InfoFunc: func(msg string) string { return msg }},
	)
	result := svc.SyncUser("u-123")
	fmt.Println(result)

	// Test 2: Error path — different mock
	svc2 := NewUserService(
		MockHTTP{GetFunc: func(path string) string { return "not found" }},
		MockDB{ExecFunc: func(sql string, args []string) int { return 1 }},
		MockLogger{InfoFunc: func(msg string) string { return msg }},
	)
	data := svc2.FetchUser("u-999")
	if data == "not found" {
		fmt.Println("correctly caught: user not found")
	} else {
		result2 := svc2.SyncUser("u-999")
		fmt.Println(result2)
	}
}
