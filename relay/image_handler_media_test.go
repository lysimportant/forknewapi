package relay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImageResponseCaptureWriter(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	t.Run("captures JSON image response while forwarding bytes", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		capture := newImageResponseCaptureWriter(c.Writer, maxCapturedImageResponseBytes)
		c.Writer = capture

		payload := `{"data":[{"url":"https://img.example.test/a.png"},{"url":"https://img.example.test/b.png"}]}`
		c.Data(http.StatusOK, "application/json", []byte(payload))

		assert.Equal(t, payload, recorder.Body.String())
		media := service.ExtractGeneratedMediaFromJSON(capture.Bytes(), "image")
		require.Len(t, media, 2)
		assert.Equal(t, "https://img.example.test/a.png", media[0].URL)
		assert.Equal(t, "https://img.example.test/b.png", media[1].URL)
	})

	t.Run("drops buffer on oversized base64 payload without truncating client response", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		capture := newImageResponseCaptureWriter(c.Writer, 128)
		c.Writer = capture

		large := `{"data":[{"b64_json":"` + strings.Repeat("A", 512) + `"}]}`
		_, err := capture.WriteString(large)
		require.NoError(t, err)

		assert.Equal(t, large, recorder.Body.String())
		assert.Nil(t, capture.Bytes())
	})
}
