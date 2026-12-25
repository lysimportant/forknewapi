package router

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-contrib/static"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSEOIndex = `<!doctype html><html><head><!--site-seo-head:start--><title>Static default title</title><meta name="description" content="static description"><!--site-seo-head:end--></head><body><!--site-seo-content--><div id="root"></div></body></html>`

// newSEOWebRouter 创建仅包含 Web 回退链的测试路由。
func newSEOWebRouter(t *testing.T, manifest string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetWebRouter(engine, WebAssets{
		IndexPage: []byte(testSEOIndex),
		SiteSEO:   []byte(manifest),
	}, func(c *gin.Context) { c.Next() })
	return engine
}

// performSEORequest 发起带指定 Host 的 Web 请求。
func performSEORequest(engine http.Handler, path, host string) *httptest.ResponseRecorder {
	return performSEORequestMethod(engine, http.MethodGet, path, host)
}

// performSEORequestMethod 发起指定方法和 Host 的 Web 请求。
func performSEORequestMethod(engine http.Handler, method, path, host string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, nil)
	request.Host = host
	engine.ServeHTTP(recorder, request)
	return recorder
}

// withSEOOption 临时设置全局站点选项并在测试结束后恢复。
func withSEOOption(t *testing.T, key, value string) {
	t.Helper()
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	previous, exists := common.OptionMap[key]
	common.OptionMap[key] = value
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		defer common.OptionMapRWMutex.Unlock()
		if exists {
			common.OptionMap[key] = previous
			return
		}
		delete(common.OptionMap, key)
	})
}

func TestWebSEOFilesUseCanonicalOriginAndPublicPricingGuard(t *testing.T) {
	withSEOOption(t, "HeaderNavModules", `{"pricing":{"enabled":false,"requireAuth":false}}`)
	engine := newSEOWebRouter(t, `{
		"origin":"https://attacker.invalid",
		"siteName":"ManSuiAI",
		"description":"site",
		"image":"/mansui-social.png",
		"pages":{"/":{"title":"home"},"/about":{"title":"about"},"/pricing":{"title":"pricing"}}
	}`)

	robots := performSEORequest(engine, "/robots.txt", "evil.example")
	require.Equal(t, http.StatusOK, robots.Code)
	assert.Equal(t, "text/plain; charset=utf-8", robots.Header().Get("Content-Type"))
	assert.Contains(t, robots.Header().Get("Cache-Control"), "no-cache")
	assert.Contains(t, robots.Body.String(), "Sitemap: https://api.lolicon.beer/sitemap.xml")
	assert.NotContains(t, robots.Body.String(), "evil.example")

	sitemap := performSEORequest(engine, "/sitemap.xml", "evil.example")
	require.Equal(t, http.StatusOK, sitemap.Code)
	assert.Equal(t, "application/xml; charset=utf-8", sitemap.Header().Get("Content-Type"))
	assert.Contains(t, sitemap.Body.String(), "<loc>https://api.lolicon.beer/</loc>")
	assert.Contains(t, sitemap.Body.String(), "<loc>https://api.lolicon.beer/about</loc>")
	var sitemapDocument sitemapURLSet
	require.NoError(t, xml.Unmarshal(sitemap.Body.Bytes(), &sitemapDocument))
	assert.Contains(t, sitemapDocument.URLs, sitemapURL{
		Location: "https://api.lolicon.beer/brand/starwhale.html",
		LastMod:  "2026-12-24",
	})
	assert.Contains(t, sitemap.Body.String(), "<lastmod>"+sitemapLastMod+"</lastmod>")
	assert.Contains(t, sitemap.Body.String(), "<priority>1.0</priority>")
	assert.Contains(t, sitemap.Body.String(), "<priority>0.8</priority>")
	assert.NotContains(t, sitemap.Body.String(), "/pricing</loc>")
	assert.NotContains(t, sitemap.Body.String(), "attacker.invalid")
}

func TestWebSEOStarwhaleUsesStaticHTML(t *testing.T) {
	directory := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(directory, "brand"), 0o700))
	const staticPage = "<!doctype html><title>星鲸品牌资源</title>"
	require.NoError(t, os.WriteFile(filepath.Join(directory, "brand", "starwhale.html"), []byte(staticPage), 0o600))

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	manifest := defaultSiteSEOManifest()
	engine.NoRoute(
		serveWebSEOFiles(manifest),
		serveKnownWebRoutes(manifest, []byte(testSEOIndex)),
		middleware.ServeFrontendFiles(static.LocalFile(directory, false)),
		func(c *gin.Context) { serveRenderedWebIndex(c, manifest, []byte(testSEOIndex), http.StatusNotFound) },
	)

	const resourcePath = "/brand/starwhale.html"
	get := performSEORequest(engine, resourcePath, "api.lolicon.beer")
	require.Equal(t, http.StatusOK, get.Code)
	assert.Contains(t, get.Header().Get("Content-Type"), "text/html")
	assert.Empty(t, get.Header().Get("X-Robots-Tag"))
	assert.Equal(t, staticPage, get.Body.String())

	head := performSEORequestMethod(engine, http.MethodHead, resourcePath, "api.lolicon.beer")
	require.Equal(t, http.StatusOK, head.Code)
	assert.Equal(t, get.Header().Get("Content-Type"), head.Header().Get("Content-Type"))
	assert.Empty(t, head.Body.String())
}

func TestWebSEOAboutLinksToStarwhaleResources(t *testing.T) {
	withSEOOption(t, "About", "")
	manifest, err := os.ReadFile(filepath.Join("..", "web", "public", "site-seo.json"))
	require.NoError(t, err)

	page := performSEORequest(newSEOWebRouter(t, string(manifest)), "/about", "api.lolicon.beer")
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `<a href="/brand/starwhale.html">星鲸品牌资源</a>`)
}

func TestSEOEndpointsAndPagesReturnEmptyHEADBodies(t *testing.T) {
	engine := newSEOWebRouter(t, `{"siteName":"ManSuiAI","pages":{"/":{"title":"home"},"/about":{"title":"about"}}}`)
	for _, path := range []string{"/robots.txt", "/sitemap.xml", "/", "/about", "/404", "/missing"} {
		response := performSEORequestMethod(engine, http.MethodHead, path, "api.lolicon.beer")
		assert.Empty(t, response.Body.String(), path)
		if path == "/404" || path == "/missing" {
			assert.Equal(t, http.StatusNotFound, response.Code, path)
			continue
		}
		assert.Equal(t, http.StatusOK, response.Code, path)
	}
}

func TestKnownWebRoutePrecedesRealStaticIndexAndRedirectsIndexHTML(t *testing.T) {
	directory := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(directory, "index.html"), []byte("static index bypassed"), 0o600))
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	manifest := defaultSiteSEOManifest()
	engine.NoRoute(
		serveKnownWebRoutes(manifest, []byte(testSEOIndex)),
		static.Serve("/", static.LocalFile(directory, false)),
		func(c *gin.Context) { c.String(http.StatusTeapot, "fallback") },
	)

	root := performSEORequest(engine, "/", "api.lolicon.beer")
	require.Equal(t, http.StatusOK, root.Code)
	assert.Contains(t, root.Body.String(), defaultSiteTitle)
	assert.NotContains(t, root.Body.String(), "static index bypassed")

	index := performSEORequest(engine, "/index.html", "api.lolicon.beer")
	require.Equal(t, http.StatusMovedPermanently, index.Code)
	assert.Equal(t, "/", index.Header().Get("Location"))
	assert.Equal(t, "noindex, nofollow", index.Header().Get("X-Robots-Tag"))
	assert.Empty(t, index.Body.String())

	indexHead := performSEORequestMethod(engine, http.MethodHead, "/index.html", "api.lolicon.beer")
	require.Equal(t, http.StatusMovedPermanently, indexHead.Code)
	assert.Equal(t, "/", indexHead.Header().Get("Location"))
	assert.Empty(t, indexHead.Body.String())
}

func TestPublicWebRouteInjectsEscapedMetadataAndSemanticContent(t *testing.T) {
	withSEOOption(t, "HomePageContent", "")
	engine := newSEOWebRouter(t, `{
		"origin":"https://ignored.invalid",
		"siteName":"ManSuiAI",
		"description":"site description",
		"image":"/mansui-social.png",
		"imageAlt":"蓝发鲸鱼娘 <大肥鱼> & DeepSeek",
		"pages":{"/":{
			"title":"ManSuiAI - AI 聚合平台",
			"description":"聚合 <模型> & API",
			"heading":"可信 <标题>",
			"paragraphs":["正文 <script>alert(1)</script>"],
			"links":[{"href":"/about?x=1&y=2","label":"了解 <我们>"}]
		}}
	}`)

	response := performSEORequest(engine, "/?campaign=test", "preview.local")
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, "<title>ManSuiAI - AI 聚合平台</title>")
	assert.Contains(t, body, `<meta name="keywords" content="`+defaultSiteKeywords+`" />`)
	assert.Contains(t, body, `<meta name="baidu-site-verification" content="codeva-hc3Kov0r4k" />`)
	assert.Contains(t, body, `"alternateName":["ManSuiAI API 中转站","ManSuiAI AI 聚合平台"]`)
	assert.Contains(t, body, `<link rel="canonical" href="https://api.lolicon.beer/" />`)
	assert.Contains(t, body, `<meta property="og:image" content="https://api.lolicon.beer/mansui-social.png" />`)
	assert.Contains(t, body, `<meta property="og:locale" content="zh_CN" />`)
	assert.Contains(t, body, `<meta property="og:image:secure_url" content="https://api.lolicon.beer/mansui-social.png" />`)
	assert.Contains(t, body, `<meta property="og:image:type" content="image/png" />`)
	assert.Contains(t, body, `<meta property="og:image:width" content="1200" />`)
	assert.Contains(t, body, `<meta property="og:image:height" content="630" />`)
	assert.Contains(t, body, `<meta property="og:image:alt" content="蓝发鲸鱼娘 &lt;大肥鱼&gt; &amp; DeepSeek" />`)
	assert.Contains(t, body, `<meta name="twitter:image:alt" content="蓝发鲸鱼娘 &lt;大肥鱼&gt; &amp; DeepSeek" />`)
	assert.Contains(t, body, `"@type":"ImageObject"`)
	assert.Contains(t, body, `"caption":"蓝发鲸鱼娘 \u003c大肥鱼\u003e \u0026 DeepSeek"`)
	assert.Contains(t, body, `<section id="public-seo-content"`)
	assert.Contains(t, body, "可信 &lt;标题&gt;")
	assert.Contains(t, body, "正文 &lt;script&gt;alert(1)&lt;/script&gt;")
	assert.Contains(t, body, `href="/about?x=1&amp;y=2"`)
	assert.NotContains(t, body, "preview.local")
	assert.NotContains(t, body, "Static default title")
	assert.Empty(t, response.Header().Get("X-Robots-Tag"))
	assert.Equal(t, 1, strings.Count(body, `<title>`))
	assert.Contains(t, body, `<script id="site-jsonld" type="application/ld+json">`)
}

// TestLegacySEOImageWithoutCaption 为旧版默认图片补说明，并避免误标自定义图片。
func TestLegacySEOImageWithoutCaption(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		manifest string
		wantAlt  bool
	}{
		{name: "default image", manifest: `{"image":"/mansui-social.png"}`, wantAlt: true},
		{name: "custom image", manifest: `{"image":"/custom-share.png"}`, wantAlt: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			response := performSEORequest(newSEOWebRouter(t, testCase.manifest), "/", "api.lolicon.beer")
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			if testCase.wantAlt {
				assert.Contains(t, body, `property="og:image:alt"`)
				assert.Contains(t, body, `name="twitter:image:alt"`)
				assert.Contains(t, body, "大肥鱼")
				return
			}
			assert.Contains(t, body, `"image":"https://api.lolicon.beer/custom-share.png"`)
			assert.Contains(t, body, `<meta property="og:image:secure_url" content="https://api.lolicon.beer/custom-share.png" />`)
			assert.NotContains(t, body, `og:image:type`)
			assert.NotContains(t, body, `og:image:width`)
			assert.NotContains(t, body, `og:image:height`)
			assert.NotContains(t, body, `og:image:alt`)
			assert.NotContains(t, body, `twitter:image:alt`)
			assert.NotContains(t, body, "大肥鱼")
		})
	}
}

func TestHomeModeSEOHeadMarkerMatchesResolvedHome(t *testing.T) {
	manifest := `{"siteName":"ManSuiAI","description":"site","pages":{"/":{"title":"home","heading":"Home"},"/about":{"title":"about","heading":"About"}}}`
	tests := []struct {
		name       string
		path       string
		homeOption string
		wantMode   string
	}{
		{name: "default with query", path: "/?campaign=test", homeOption: "", wantMode: "default"},
		{name: "default with blank content", path: "/", homeOption: "  \n\t", wantMode: "default"},
		{name: "custom home", path: "/", homeOption: "https://custom.example/content", wantMode: "custom"},
		{name: "about trailing slash", path: "/about/?source=test", homeOption: "", wantMode: ""},
		{name: "private page", path: "/sign-in", homeOption: "", wantMode: ""},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			withSEOOption(t, "HomePageContent", testCase.homeOption)
			response := performSEORequest(newSEOWebRouter(t, manifest), testCase.path, "api.lolicon.beer")
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			marker := `<meta name="mansui-home-mode" content="` + testCase.wantMode + `" />`
			if testCase.wantMode == "" {
				assert.NotContains(t, body, `name="mansui-home-mode"`)
				return
			}
			assert.Equal(t, 1, strings.Count(body, marker))
		})
	}
}

func TestHomeModeSEOHeadMarkerIsNotDuplicatedOnRerender(t *testing.T) {
	withSEOOption(t, "HomePageContent", "")
	page := resolveSEOPage(defaultSiteSEOManifest(), "/", true)
	first := renderSEOIndex([]byte(testSEOIndex), page)
	second := renderSEOIndex(first, page)
	assert.Equal(t, 1, strings.Count(string(second), `name="mansui-home-mode"`))
}

func TestSEOIndexSupportsSingularAndMissingMarkerFallbacks(t *testing.T) {
	page := resolveSEOPage(defaultSiteSEOManifest(), "/", true)
	singular := renderSEOIndex([]byte(`<!doctype html><html><head><!--site-seo-head--></head><body><!--site-seo-content--><div id="root"></div></body></html>`), page)
	assert.Equal(t, 1, strings.Count(string(singular), "<title>"))
	assert.Contains(t, string(singular), `<section id="public-seo-content"`)

	withoutMarkers := renderSEOIndex([]byte(`<!doctype html><html><head><title>Legacy title</title><meta name="description" content="legacy"><meta property="og:title" content="legacy"><script type="application/ld+json">{"name":"legacy"}</script></head><body><div id="root"></div></body></html>`), page)
	output := string(withoutMarkers)
	assert.Equal(t, 1, strings.Count(output, "<title>"))
	assert.NotContains(t, output, "Legacy title")
	assert.NotContains(t, output, `content="legacy"`)
	assert.NotContains(t, output, `"name":"legacy"`)
	assert.Contains(t, output, `<script id="site-jsonld" type="application/ld+json">`)
	assert.Less(t, strings.Index(output, publicSEOContentID), strings.Index(output, `id="root"`))
}

func TestPublicWebRoutesUseDistinctMetadataAndCanonicalURLs(t *testing.T) {
	withSEOOption(t, "HeaderNavModules", `{"pricing":{"enabled":true,"requireAuth":false}}`)
	engine := newSEOWebRouter(t, `{
		"siteName":"ManSuiAI",
		"description":"site",
		"pages":{
			"/about":{"title":"About ManSuiAI","description":"About description","heading":"About"},
			"/pricing":{"title":"ManSuiAI Pricing","description":"Pricing description","heading":"Pricing"}
		}
	}`)

	about := performSEORequest(engine, "/about/?source=test", "preview.local")
	require.Equal(t, http.StatusOK, about.Code)
	aboutBody := about.Body.String()
	assert.Contains(t, aboutBody, "<title>About ManSuiAI</title>")
	assert.Contains(t, aboutBody, `content="About description"`)
	assert.Contains(t, aboutBody, `href="https://api.lolicon.beer/about"`)
	assert.Contains(t, aboutBody, `property="og:url" content="https://api.lolicon.beer/about"`)
	assert.Contains(t, aboutBody, `name="twitter:title" content="About ManSuiAI"`)
	assert.Contains(t, aboutBody, `"@type":"AboutPage"`)

	pricing := performSEORequest(engine, "/pricing", "preview.local")
	require.Equal(t, http.StatusOK, pricing.Code)
	pricingBody := pricing.Body.String()
	assert.Contains(t, pricingBody, "<title>ManSuiAI Pricing</title>")
	assert.Contains(t, pricingBody, `content="Pricing description"`)
	assert.Contains(t, pricingBody, `href="https://api.lolicon.beer/pricing"`)
	assert.Contains(t, pricingBody, `property="og:url" content="https://api.lolicon.beer/pricing"`)
	assert.Contains(t, pricingBody, `property="og:image:width" content="1200"`)
	assert.Contains(t, pricingBody, `name="twitter:title" content="ManSuiAI Pricing"`)
	assert.Contains(t, pricingBody, `"@type":"WebPage"`)
	assert.NotEqual(t, aboutBody, pricingBody)
}

func TestPrivateUnknownAndValidDeepWebRoutes(t *testing.T) {
	engine := newSEOWebRouter(t, `{"siteName":"ManSuiAI","pages":{"/":{"title":"home"},"/sign-in":{"title":"must stay private"}}}`)

	privatePage := performSEORequest(engine, "/sign-in", "api.lolicon.beer")
	require.Equal(t, http.StatusOK, privatePage.Code)
	assert.Equal(t, "noindex, nofollow", privatePage.Header().Get("X-Robots-Tag"))
	assert.Contains(t, privatePage.Body.String(), `<meta name="robots" content="noindex, nofollow" />`)
	assert.Contains(t, privatePage.Body.String(), "<title>"+defaultSiteTitle+"</title>")
	assert.NotContains(t, privatePage.Body.String(), `name="keywords"`)
	assert.NotContains(t, privatePage.Body.String(), `name="baidu-site-verification"`)
	assert.NotContains(t, privatePage.Body.String(), `rel="canonical"`)
	assert.NotContains(t, privatePage.Body.String(), "must stay private")

	sectionPage := performSEORequest(engine, "/system-settings/security", "api.lolicon.beer")
	require.Equal(t, http.StatusOK, sectionPage.Code)
	assert.Equal(t, "noindex, nofollow", sectionPage.Header().Get("X-Robots-Tag"))

	deepPage := performSEORequest(engine, "/system-settings/security/rate-limit", "api.lolicon.beer")
	require.Equal(t, http.StatusOK, deepPage.Code)
	assert.Equal(t, "noindex, nofollow", deepPage.Header().Get("X-Robots-Tag"))

	legacyPage := performSEORequest(engine, "/console/models", "api.lolicon.beer")
	require.Equal(t, http.StatusOK, legacyPage.Code)

	for _, testCase := range []struct {
		path   string
		status int
	}{
		{path: "/studio/canvas", status: http.StatusOK},
		{path: "/studio/image", status: http.StatusOK},
		{path: "/studio/video", status: http.StatusOK},
		{path: "/studio/does-not-exist", status: http.StatusNotFound},
		{path: "/studio/canvas/does-not-exist", status: http.StatusNotFound},
	} {
		t.Run(testCase.path, func(t *testing.T) {
			response := performSEORequest(engine, testCase.path, "api.lolicon.beer")
			require.Equal(t, testCase.status, response.Code)
			assert.Equal(t, "noindex, nofollow", response.Header().Get("X-Robots-Tag"))
			assert.Contains(t, response.Body.String(), `<meta name="robots" content="noindex, nofollow" />`)
			assert.Contains(t, response.Body.String(), `<div id="root"></div>`)
		})
	}

	unknownPage := performSEORequest(engine, "/this-route-does-not-exist", "api.lolicon.beer")
	require.Equal(t, http.StatusNotFound, unknownPage.Code)
	assert.Equal(t, "noindex, nofollow", unknownPage.Header().Get("X-Robots-Tag"))
	assert.Contains(t, unknownPage.Body.String(), `<div id="root"></div>`)

	explicitNotFound := performSEORequest(engine, "/404", "api.lolicon.beer")
	require.Equal(t, http.StatusNotFound, explicitNotFound.Code)
	assert.Equal(t, "noindex, nofollow", explicitNotFound.Header().Get("X-Robots-Tag"))
}

func TestCustomPublicContentKeepsNeutralSEOAndFallbackBody(t *testing.T) {
	manifest := `{
		"siteName":"ManSuiAI",
		"description":"Neutral site description",
		"pages":{
			"/":{"title":"Default marketing claim","description":"Default claim","heading":"Default heading","paragraphs":["Default body"]},
			"/about":{"title":"Default about claim","description":"Default about description","heading":"Default about heading","paragraphs":["Default about body"]}
		}
	}`
	for _, testCase := range []struct {
		name      string
		optionKey string
		routePath string
	}{
		{name: "home", optionKey: "HomePageContent", routePath: "/"},
		{name: "about", optionKey: "About", routePath: "/about"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			withSEOOption(t, testCase.optionKey, "https://custom.example/content")
			engine := newSEOWebRouter(t, manifest)

			response := performSEORequest(engine, testCase.routePath, "api.lolicon.beer")
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			assert.Contains(t, body, "<title>"+defaultSiteTitle+"</title>")
			assert.Contains(t, body, "Neutral site description")
			assert.NotContains(t, body, "Default")
			assert.Contains(t, body, `<section id="public-seo-content"`)
			assert.Contains(t, body, "<h1>ManSuiAI</h1>")
			assert.Contains(t, body, "<p>Neutral site description</p>")
			assert.Contains(t, body, `<nav aria-label="相关页面">`)
			assert.Contains(t, body, `href="/"`)
			assert.Contains(t, body, `href="/about"`)
		})
	}
}
