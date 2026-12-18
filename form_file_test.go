package zen

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"testing"
)

func TestFormFile_NilRequest(t *testing.T) {
	var c Ctx
	if _, _, err := c.FormFile("file"); err == nil {
		t.Fatal("FormFile without request should fail")
	}
}

func TestFormFile_SingleFile(t *testing.T) {
	app := New(":0")
	var capturedHeader *multipart.FileHeader
	var capturedContent []byte
	app.POST("/upload", func(c *Ctx) error {
		h, content, err := c.ReadFile("file")
		if err != nil {
			c.Error(400, err.Error())
			return nil
		}
		capturedHeader = h
		capturedContent = content
		c.String(200, "ok")
		return nil
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "test.txt")
	_, _ = part.Write([]byte("hello world"))
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if capturedHeader.Filename != "test.txt" {
		t.Fatalf("filename = %q, want %q", capturedHeader.Filename, "test.txt")
	}
	if string(capturedContent) != "hello world" {
		t.Fatalf("content = %q, want %q", capturedContent, "hello world")
	}
}

func TestFormFile_MissingField(t *testing.T) {
	app := New(":0")
	app.POST("/upload", func(c *Ctx) error {
		_, _, err := c.FormFile("nonexistent")
		if err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestFormFiles_MultipleFiles(t *testing.T) {
	app := New(":0")
	var capturedContent [][]byte
	app.POST("/uploads", func(c *Ctx) error {
		headers, err := c.FormFiles("files")
		if err != nil {
			c.Error(400, err.Error())
			return nil
		}
		for _, h := range headers {
			file, err := h.Open()
			if err != nil {
				c.Error(500, err.Error())
				return nil
			}
			content, _ := io.ReadAll(file)
			_ = file.Close()
			capturedContent = append(capturedContent, content)
		}
		c.String(200, "ok")
		return nil
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for i := 1; i <= 3; i++ {
		part, _ := writer.CreateFormFile("files", fmt.Sprintf("file%d.txt", i))
		_, _ = fmt.Fprintf(part, "content%d", i)
	}
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/uploads", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if len(capturedContent) != 3 {
		t.Fatalf("files = %d, want 3", len(capturedContent))
	}
	if string(capturedContent[0]) != "content1" {
		t.Fatalf("content = %q", string(capturedContent[0]))
	}
}

func TestFormFiles_NoFiles(t *testing.T) {
	app := New(":0")
	app.POST("/uploads", func(c *Ctx) error {
		_, err := c.FormFiles("files")
		if err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/uploads", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}
