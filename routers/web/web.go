// Copyright 2017 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package web

import (
	"net/http"
	"strings"

	audit_model "gitea.dev/models/audit"
	auth_model "gitea.dev/models/auth"
	"gitea.dev/models/perm"
	"gitea.dev/models/unit"
	"gitea.dev/modules/consts"
	"gitea.dev/modules/git"
	"gitea.dev/modules/graceful"
	"gitea.dev/modules/imagecaptcha"
	"gitea.dev/modules/log"
	"gitea.dev/modules/metrics"
	"gitea.dev/modules/public"
	"gitea.dev/modules/reqctx"
	"gitea.dev/modules/session"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/modules/structs"
	"gitea.dev/modules/web"
	"gitea.dev/modules/web/middleware"
	"gitea.dev/modules/web/routing"
	"gitea.dev/modules/web/types"
	tfmodule "gitea.dev/routers/api/packages/terraform_module"
	"gitea.dev/routers/common"
	org_routes "gitea.dev/routers/common/organization"
	"gitea.dev/routers/web/admin"
	"gitea.dev/routers/web/auth"
	"gitea.dev/routers/web/devtest"
	"gitea.dev/routers/web/explore"
	"gitea.dev/routers/web/feed"
	"gitea.dev/routers/web/healthcheck"
	"gitea.dev/routers/web/misc"
	"gitea.dev/routers/web/odm"
	"gitea.dev/routers/web/org"
	org_setting "gitea.dev/routers/web/org/setting"
	"gitea.dev/routers/web/repo"
	"gitea.dev/routers/web/repo/actions"
	repo_setting "gitea.dev/routers/web/repo/setting"
	shared_actions "gitea.dev/routers/web/shared/actions"
	"gitea.dev/routers/web/shared/project"
	"gitea.dev/routers/web/user"
	user_setting "gitea.dev/routers/web/user/setting"
	"gitea.dev/routers/web/user/setting/security"
	gitea_websocket "gitea.dev/routers/web/websocket"
	auth_service "gitea.dev/services/auth"
	"gitea.dev/services/context"
	"gitea.dev/services/forms"

	chi_middleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/klauspost/compress/gzhttp"
	"github.com/prometheus/client_golang/prometheus"
)

var GzipMinSize = 1400 // min size to compress for the body size of response

// optionsCorsHandler return a http handler which sets CORS options if enabled by config, it blocks non-CORS OPTIONS requests.
func optionsCorsHandler() func(next http.Handler) http.Handler {
	var corsHandler func(next http.Handler) http.Handler
	if setting.CORSConfig.Enabled {
		corsHandler = cors.Handler(cors.Options{
			AllowedOrigins:   setting.CORSConfig.AllowDomain,
			AllowedMethods:   setting.CORSConfig.Methods,
			AllowCredentials: setting.CORSConfig.AllowCredentials,
			AllowedHeaders:   setting.CORSConfig.Headers,
			MaxAge:           int(setting.CORSConfig.MaxAge.Seconds()),
		})
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodOptions {
				if corsHandler != nil && r.Header.Get("Access-Control-Request-Method") != "" {
					corsHandler(next).ServeHTTP(w, r)
				} else {
					// it should explicitly deny OPTIONS requests if CORS handler is not executed, to avoid the next GET/POST handler being incorrectly called by the OPTIONS request
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
				return
			}
			// for non-OPTIONS requests, call the CORS handler to add some related headers like "Vary"
			if corsHandler != nil {
				corsHandler(next).ServeHTTP(w, r)
			} else {
				next.ServeHTTP(w, r)
			}
		})
	}
}

type AuthMiddleware struct {
	AllowOAuth2       types.PreMiddlewareProvider
	AllowBasic        types.PreMiddlewareProvider
	AllowDeployToken  types.PreMiddlewareProvider
	MiddlewareHandler func(*context.Context)
}

func newWebAuthMiddleware() *AuthMiddleware {
	type keyAllowOAuth2 struct{}
	type keyAllowBasic struct{}
	type keyAllowDeployToken struct{}
	webAuth := &AuthMiddleware{}

	middlewareSetContextValue := func(key, val any) types.PreMiddlewareProvider {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				dataStore := reqctx.GetRequestDataStore(r.Context())
				dataStore.SetContextValue(key, val)
				next.ServeHTTP(w, r)
			})
		}
	}

	webAuth.AllowBasic = middlewareSetContextValue(keyAllowBasic{}, true)
	webAuth.AllowOAuth2 = middlewareSetContextValue(keyAllowOAuth2{}, true)
	webAuth.AllowDeployToken = middlewareSetContextValue(keyAllowDeployToken{}, true)

	enableSSPI := consts.IsWindows && auth_model.IsSSPIEnabled(graceful.GetManager().ShutdownContext())
	webAuth.MiddlewareHandler = func(ctx *context.Context) {
		allowBasic := ctx.GetContextValue(keyAllowBasic{}) == true
		allowOAuth2 := ctx.GetContextValue(keyAllowOAuth2{}) == true
		allowDeployToken := ctx.GetContextValue(keyAllowDeployToken{}) == true

		group := auth_service.NewGroup()

		// Most auth methods should ignore the user id stored in the session.
		// If the auth succeeds, it must use the user id from the auth method to make sure the new login succeeds.
		if allowOAuth2 {
			group.Add(&auth_service.OAuth2{})
		}
		if allowDeployToken {
			group.Add(&auth_service.DeployToken{}) // before Basic, which would try the token as a password
		}
		if allowBasic {
			group.Add(&auth_service.Basic{})
		}

		// Sessionless means the route's auth can be done without web ui, then it doesn't need to create a session
		// For example: accessing git via http, access rss feeds, downloading attachments, etc
		isSessionless := allowOAuth2 || allowBasic || allowDeployToken

		if setting.Service.EnableReverseProxyAuth {
			// reverse-proxy should before Session, otherwise the header will be ignored if user has login
			group.Add(&auth_service.ReverseProxy{CreateSession: !isSessionless})
		}

		// The Session plugin will skip authentication for users that have already signed in.
		group.Add(&auth_service.Session{})

		if enableSSPI {
			// it MUST be the last, see the comment of SSPI
			group.Add(&auth_service.SSPI{CreateSession: !isSessionless})
		}

		ar, err := common.AuthShared(ctx.Base, ctx.Session, group)
		if err != nil {
			log.Error("Failed to verify user: %v", err)
			ctx.HTTPError(http.StatusUnauthorized, "Failed to authenticate user")
			return
		}
		ctx.Doer = ar.Doer
		ctx.IsSigned = ar.Doer != nil
		ctx.IsBasicAuth = ar.IsBasicAuth
		if ctx.Doer == nil {
			// ensure the session uid is deleted
			_ = ctx.Session.Delete(session.KeyUID)
		}
	}
	return webAuth
}

// verifyAuthWithOptionsWeb checks authentication according to options
func verifyAuthWithOptionsWeb(options *common.VerifyOptions) func(ctx *context.Context) {
	crossOriginProtection := http.NewCrossOriginProtection()

	return func(ctx *context.Context) {
		// Check prohibit login users.
		if ctx.IsSigned {
			check := common.CheckSignedInUser(ctx.Doer, ctx.Session)
			if check.NeedActivateAccount {
				ctx.Data["Title"] = ctx.Tr("auth.active_your_account")
				ctx.HTML(http.StatusOK, "user/auth/activate")
				return
			} else if check.LoginIsProhibited {
				// FIXME: there are a lot of "Failed authentication attempt" log messages, and there are many problems:
				// * Inconsistent log levels: sometimes "info" sometimes "warning"
				// * Unclear criteria, no context: invalid password, prohibited user, etc.
				// It was designed for "fail2ban". If it is still really useful, need to improve or clean up.
				log.Info("Failed authentication attempt for %s from %s (prohibited)", ctx.Doer.Name, ctx.RemoteAddr())
				ctx.Data["Title"] = ctx.Tr("auth.prohibit_login")
				ctx.HTML(http.StatusOK, "user/auth/prohibit_login")
				return
			} else if check.NeedChangePassword {
				// The「美源车间」pages are entered through DingTalk on a phone and do
				// not use the password, so the first change is left to the PC site.
				if ctx.Req.URL.Path != "/user/settings/change_password" && !odm.IsProductionAssistantPath(ctx.Req.URL.Path) {
					if strings.HasPrefix(ctx.Req.UserAgent(), "git") {
						ctx.HTTPError(http.StatusUnauthorized, ctx.Locale.TrString("auth.must_change_password"))
						return
					}
					ctx.Redirect(setting.AppSubURL + "/user/settings/change_password")
					return
				}
			} else if ctx.Req.URL.Path == "/user/settings/change_password" {
				// make sure that the form cannot be accessed by users who don't need this
				ctx.Redirect(setting.AppSubURL + "/")
				return
			}
		}

		// When a signed-in user visits a page that requires sign-out (e.g.: "/user/login"), redirect to home (or alternate location)
		if options.SignOutRequired && ctx.IsSigned && ctx.Req.URL.RequestURI() != "/" {
			ctx.RedirectToCurrentSite(ctx.FormString("redirect_to"))
			return
		}

		if !options.SignOutRequired && !options.DisableCrossOriginProtection {
			if err := crossOriginProtection.Check(ctx.Req); err != nil {
				http.Error(ctx.Resp, err.Error(), http.StatusForbidden)
				return
			}
		}

		if options.SignInRequired && !ctx.IsSigned {
			ctx.RedirectForLogin(middleware.RedirectLinkUserLogin(ctx.Req))
			return
		}

		// Redirect to log in page if auto-signin info is provided and has not signed in.
		if !options.SignOutRequired && !ctx.IsSigned && ctx.GetSiteCookie(setting.CookieRememberName) != "" {
			ctx.RedirectForLogin(middleware.RedirectLinkUserLogin(ctx.Req))
			return
		}

		if options.AdminRequired {
			if !ctx.Doer.IsAdmin {
				ctx.HTTPError(http.StatusForbidden)
				return
			}
			ctx.Data["PageIsAdmin"] = true
		}
	}
}

func ctxDataSet(data reqctx.ContextData) func(ctx *context.Context) {
	return func(ctx *context.Context) {
		ctx.Data.MergeFrom(data)
	}
}

const RouterMockPointBeforeWebRoutes = "before-web-routes"

// Routes returns all web routes
func Routes() *web.Router {
	routes := web.NewRouter()

	// GetHead allows a HEAD request redirect to GET if HEAD method is not defined for that route
	routes.BeforeRouting(chi_middleware.GetHead)
	routes.BeforeRouting(user.UsernamePreRoute)

	routes.Head("/", misc.DummyOK) // for health check - doesn't need to be passed through gzip handler
	routes.Methods("GET, HEAD, OPTIONS", "/assets/*", routing.MarkLogLevelTrace, public.AssetsCors(), public.FileHandlerFunc())
	routes.Methods("GET, HEAD", "/avatars/*", avatarStorageHandler(setting.Avatar.Storage, "avatars", storage.Avatars))
	routes.Methods("GET, HEAD", "/repo-avatars/*", avatarStorageHandler(setting.RepoAvatar.Storage, "repo-avatars", storage.RepoAvatars))
	routes.Methods("GET, HEAD", "/favicon.ico", misc.StaticRedirect("/assets/img/favicon.png"))

	// HINT: USERNAME-AVATAR-APPLE-TOUCH-ICON: these two paths conflict with "/{username}.png"
	routes.Methods("GET, HEAD", "/apple-touch-icon.png", misc.StaticRedirect("/assets/img/apple-touch-icon.png"))
	routes.Methods("GET, HEAD", "/apple-touch-icon-precomposed.png", misc.StaticRedirect("/assets/img/apple-touch-icon.png"))

	var mid []any

	if setting.EnableGzip {
		// random jitter is recommended by: https://pkg.go.dev/github.com/klauspost/compress/gzhttp#readme-breach-mitigation
		// compression level 6 is the gzip default and a good general tradeoff between speed, CPU usage, and compression
		wrapper, err := gzhttp.NewWrapper(gzhttp.RandomJitter(32, 0, false), gzhttp.MinSize(GzipMinSize), gzhttp.CompressionLevel(6))
		if err != nil {
			log.Fatal("gzhttp.NewWrapper failed: %v", err)
		}
		mid = append(mid, wrapper)
	}

	if setting.Service.EnableCaptcha && setting.Service.CaptchaType == setting.ImageCaptcha {
		routes.Methods("GET,HEAD", `/captcha`, append(mid, imagecaptcha.ServeImage)...)
	}

	if setting.Metrics.Enabled {
		prometheus.MustRegister(metrics.NewCollector())
		routes.Get("/metrics", append(mid, Metrics)...)
	}

	routes.Methods("GET,HEAD", "/robots.txt", append(mid, misc.RobotsTxt)...)
	routes.Get("/-/actions/artifacts/{artifact_id}/{expires}/{signature}/*", append(mid, actions.ArtifactsPreviewRawView)...) // no session, the sandboxed frame sends no cookie
	routes.Get("/ssh_info", misc.SSHInfo)
	routes.Get("/api/healthz", healthcheck.Check)

	mid = append(mid, common.MustInitSessioner(), context.Contexter(), common.AuditOrigin(audit_model.OriginUI))

	// Get user from session if logged in.
	webAuth := newWebAuthMiddleware()
	mid = append(mid, webAuth.MiddlewareHandler)

	if setting.API.EnableSwagger {
		// Note: The route is here but no in API routes because it renders a web page
		routes.Get("/api/swagger", append(mid, misc.Swagger)...) // Render V1 by default
	}

	mid = append(mid, goGet)
	mid = append(mid, common.PageGlobalData)
	mid = append(mid, odm.MenuNavigation)
	mid = append(mid, common.BlockExpensive(), common.QoS(), web.RouterMockPoint(RouterMockPointBeforeWebRoutes))

	webRoutes := web.NewRouter()
	webRoutes.AfterRouting(mid...)
	registerWebRoutes(webRoutes, webAuth)

	routes.Mount("", webRoutes)
	return routes
}

// optSignInFromAnyOrigin means that the user can (optionally) be signed in from any origin (no cross-origin protection)
//   - With CORS middleware: CORS middleware does the preflight request handling, the requests has Sec-Fetch-Site header.
//     The CORS mechanism already protects cross-origin requests, and the CrossOriginProtection has no "allowed origin" list, so disable CrossOriginProtection.
//   - For non-browser client requests: git clone via http, no Sec-Fetch-Site header.
//     Such requests are not cross-origin requests, so disable CrossOriginProtection.
var optSignInFromAnyOrigin = verifyAuthWithOptionsWeb(&common.VerifyOptions{DisableCrossOriginProtection: true})

func addProjectWorkflowRoutes(m *web.Router) {
	m.Post("/workflows", project.CreateWorkflow)
	m.Post("/workflows/{workflow_id}", project.UpdateWorkflow)
	m.Post("/workflows/{workflow_id}/delete", project.DeleteWorkflow)
}

// addProjectBoardRoutes registers a board's column and card routes, shared by the
// repository and owner mount points.
func addProjectBoardRoutes(m *web.Router) {
	// TODO: improper name. Others are "delete project", "edit project", but this one is "move columns"
	m.Post("/move", project.MoveColumns)
	m.Post("/columns/new", web.Bind[*forms.EditProjectColumnForm](), project.AddColumnToProjectPost)
	m.Group("/{columnID}", func() {
		m.Put("", web.Bind[*forms.EditProjectColumnForm](), project.EditProjectColumn)
		m.Delete("", project.DeleteProjectColumn)
		m.Post("/default", project.SetDefaultProjectColumn)
		m.Post("/move", project.MoveIssues)
	})
}

// registerWebRoutes register routes
func registerWebRoutes(m *web.Router, webAuth *AuthMiddleware) {
	// middleware: required to be signed in or signed out
	reqSignIn := verifyAuthWithOptionsWeb(&common.VerifyOptions{SignInRequired: true})
	reqSignOut := verifyAuthWithOptionsWeb(&common.VerifyOptions{SignOutRequired: true})
	// middleware: optional sign in (if signed in, use the user as doer, if not, no doer)
	optSignInHome := verifyAuthWithOptionsWeb(&common.VerifyOptions{SignInRequired: false}) // site home doesn't need "require sign-in" protection
	optSignIn := verifyAuthWithOptionsWeb(&common.VerifyOptions{SignInRequired: setting.Service.RequireSignInViewStrict})
	optExploreSignIn := verifyAuthWithOptionsWeb(&common.VerifyOptions{SignInRequired: setting.Service.RequireSignInViewStrict || setting.Service.Explore.RequireSigninView})
	// middleware: only apply CrossOriginProtection
	crossOriginProtect := verifyAuthWithOptionsWeb(&common.VerifyOptions{DisableCrossOriginProtection: false})

	oauth2Enabled := func(ctx *context.Context) {
		if !setting.OAuth2.Enabled {
			ctx.HTTPError(http.StatusForbidden)
			return
		}
	}

	reqMilestonesDashboardPageEnabled := func(ctx *context.Context) {
		if !setting.Service.ShowMilestonesDashboardPage {
			ctx.HTTPError(http.StatusForbidden)
			return
		}
	}

	// webhooksEnabled requires webhooks to be enabled by admin.
	webhooksEnabled := func(ctx *context.Context) {
		if setting.DisableWebhooks {
			ctx.HTTPError(http.StatusForbidden)
			return
		}
	}

	starsEnabled := func(ctx *context.Context) {
		if setting.Repository.DisableStars {
			ctx.HTTPError(http.StatusForbidden)
			return
		}
	}

	lfsServerEnabled := func(ctx *context.Context) {
		if !setting.LFS.StartServer {
			ctx.HTTPError(http.StatusNotFound)
			return
		}
	}

	federationEnabled := func(ctx *context.Context) {
		if !setting.Federation.Enabled {
			ctx.HTTPError(http.StatusNotFound)
			return
		}
	}

	dlSourceEnabled := func(ctx *context.Context) {
		if setting.Repository.DisableDownloadSourceArchives {
			ctx.HTTPError(http.StatusNotFound)
			return
		}
	}

	sitemapEnabled := func(ctx *context.Context) {
		if !setting.Other.EnableSitemap {
			ctx.HTTPError(http.StatusNotFound)
			return
		}
	}

	packagesEnabled := func(ctx *context.Context) {
		if !setting.Packages.Enabled {
			ctx.HTTPError(http.StatusForbidden)
			return
		}
	}

	feedEnabled := func(ctx *context.Context) {
		if !setting.Other.EnableFeed {
			ctx.HTTPError(http.StatusNotFound)
			return
		}
	}

	reqAnyRepoUnitAccess := func(unitType unit.Type, accessMode perm.AccessMode, ignoreGlobal bool) func(ctx *context.Context) {
		return func(ctx *context.Context) {
			// only check global disabled units when ignoreGlobal is false
			if !ignoreGlobal && unitType.UnitGlobalDisabled() {
				ctx.NotFound()
				return
			}
			if ctx.ContextUser.IsOrganization() {
				if ctx.Org.Organization.AnyRepoUnitPermission(ctx, ctx.Doer, unitType) < accessMode {
					ctx.NotFound()
					return
				}
			}
		}
	}

	addWebhookAddRoutes := func() {
		m.Get("/{type}/new", repo_setting.WebhooksNew)
		m.Post("/gitea/new", web.Bind[*forms.NewWebhookForm](), repo_setting.GiteaHooksNewPost)
		m.Post("/gogs/new", web.Bind[*forms.NewGogshookForm](), repo_setting.GogsHooksNewPost)
		m.Post("/slack/new", web.Bind[*forms.NewSlackHookForm](), repo_setting.SlackHooksNewPost)
		m.Post("/discord/new", web.Bind[*forms.NewDiscordHookForm](), repo_setting.DiscordHooksNewPost)
		m.Post("/dingtalk/new", web.Bind[*forms.NewDingtalkHookForm](), repo_setting.DingtalkHooksNewPost)
		m.Post("/telegram/new", web.Bind[*forms.NewTelegramHookForm](), repo_setting.TelegramHooksNewPost)
		m.Post("/matrix/new", web.Bind[*forms.NewMatrixHookForm](), repo_setting.MatrixHooksNewPost)
		m.Post("/msteams/new", web.Bind[*forms.NewMSTeamsHookForm](), repo_setting.MSTeamsHooksNewPost)
		m.Post("/feishu/new", web.Bind[*forms.NewFeishuHookForm](), repo_setting.FeishuHooksNewPost)
		m.Post("/wechatwork/new", web.Bind[*forms.NewWechatWorkHookForm](), repo_setting.WechatworkHooksNewPost)
		m.Post("/packagist/new", web.Bind[*forms.NewPackagistHookForm](), repo_setting.PackagistHooksNewPost)
	}

	addWebhookEditRoutes := func() {
		m.Post("/gitea/{id}", web.Bind[*forms.NewWebhookForm](), repo_setting.GiteaHooksEditPost)
		m.Post("/gogs/{id}", web.Bind[*forms.NewGogshookForm](), repo_setting.GogsHooksEditPost)
		m.Post("/slack/{id}", web.Bind[*forms.NewSlackHookForm](), repo_setting.SlackHooksEditPost)
		m.Post("/discord/{id}", web.Bind[*forms.NewDiscordHookForm](), repo_setting.DiscordHooksEditPost)
		m.Post("/dingtalk/{id}", web.Bind[*forms.NewDingtalkHookForm](), repo_setting.DingtalkHooksEditPost)
		m.Post("/telegram/{id}", web.Bind[*forms.NewTelegramHookForm](), repo_setting.TelegramHooksEditPost)
		m.Post("/matrix/{id}", web.Bind[*forms.NewMatrixHookForm](), repo_setting.MatrixHooksEditPost)
		m.Post("/msteams/{id}", web.Bind[*forms.NewMSTeamsHookForm](), repo_setting.MSTeamsHooksEditPost)
		m.Post("/feishu/{id}", web.Bind[*forms.NewFeishuHookForm](), repo_setting.FeishuHooksEditPost)
		m.Post("/wechatwork/{id}", web.Bind[*forms.NewWechatWorkHookForm](), repo_setting.WechatworkHooksEditPost)
		m.Post("/packagist/{id}", web.Bind[*forms.NewPackagistHookForm](), repo_setting.PackagistHooksEditPost)
	}

	addSettingsVariablesRoutes := func() {
		m.Group("/variables", func() {
			m.Get("", shared_actions.Variables)
			m.Post("/new", web.Bind[*forms.EditVariableForm](), shared_actions.VariableCreate)
			m.Post("/{variable_id}/edit", web.Bind[*forms.EditVariableForm](), shared_actions.VariableUpdate)
			m.Post("/{variable_id}/delete", shared_actions.VariableDelete)
		})
	}

	addSettingsSecretsRoutes := func() {
		m.Group("/secrets", func() {
			m.Get("", repo_setting.Secrets)
			m.Post("", web.Bind[*forms.AddSecretForm](), repo_setting.SecretsPost)
			m.Post("/delete", repo_setting.SecretsDelete)
		})
	}

	addSettingsRunnersRoutes := func() {
		m.Group("/runners", func() {
			m.Get("", shared_actions.Runners)
			m.Combo("/{runnerid}").Get(shared_actions.RunnersEdit).
				Post(web.Bind[*forms.EditRunnerForm](), shared_actions.RunnersEditPost)
			m.Post("/{runnerid}/update-runner", shared_actions.RunnerUpdatePost)
			m.Post("/{runnerid}/delete", shared_actions.RunnerDeletePost)
			m.Post("/reset_registration_token", shared_actions.ResetRunnerRegistrationToken)
		})
	}

	addSettingsScopedWorkflowsRoutes := func() {
		m.Group("/scoped-workflows", func() {
			m.Get("", shared_actions.ScopedWorkflows)
			m.Post("/add", shared_actions.ScopedWorkflowAdd)
			m.Post("/required", shared_actions.ScopedWorkflowSetRequired)
			m.Post("/remove", shared_actions.ScopedWorkflowRemove)
		})
	}

	// FIXME: not all routes need go through same middleware.
	// Especially some AJAX requests, we can reduce middleware number to improve performance.

	m.Get("/", optSignInHome, Home)
	// ODM workspace
	m.Get("/odm", reqSignIn, odm.Index)
	// 「美源车间」(T22): the closed DingTalk mobile entry. It does not use
	// reqSignIn, so a signed-out visitor is sent to its own DingTalk sign-in and
	// never to the PLM login page; the handlers check the account and the grant.
	m.Group("/odm/production-assistant", func() {
		m.Get("", odm.ProductionAssistantHome)
		m.Get("/login", auth.DingTalkWorkshopSignIn)
		m.Get("/api/summary", odm.ProductionAssistantSummary)
		m.Get("/api/units/{id}", odm.ProductionAssistantDetail)
		m.Post("/api/scan", odm.ProductionAssistantScan)
		m.Any("/*", odm.ProductionAssistantNotFound)
	})

	m.Group("/odm/packing", func() {
		m.Get("", odm.PackingManagement)
		m.Get("/export", odm.PackingExport)
		m.Post("", odm.PackingManagementWrite)
	}, reqSignIn)

	// "我的审批" is the approver entry point. It only needs a signed-in account:
	// approving a task is authorized by the task assignment, not by the site
	// administrator flag.
	m.Get("/-/approvals", reqSignIn, odm.MyApprovalList)
	m.Get("/-/approvals/{id}", reqSignIn, odm.MyApprovalDetail)
	m.Post("/-/approvals/tasks/{id}/decide", reqSignIn, odm.MyApprovalDecide)
	m.Post("/-/approvals/{id}/resubmit", reqSignIn, odm.MyApprovalResubmit)
	m.Post("/-/approvals/{id}/withdraw", reqSignIn, odm.MyApprovalWithdraw)
	// Avatar menu theme switch. It sits outside /odm so the menu guard never
	// redirects the POST of an account without the workbench page.
	m.Post("/-/odm-theme", reqSignIn, odm.ThemeSwitch)
	m.Get("/odm/demo", reqSignIn, odm.DemoPreview)
	m.Get("/odm/demo/{page}", reqSignIn, odm.DemoPreview)
	m.Get("/odm/projects", reqSignIn, odm.ProjectList)
	m.Get("/odm/projects/export", reqSignIn, odm.ReqPerm("odm:project:export"), odm.ProjectExport)
	m.Post("/odm/projects/export", reqSignIn, odm.ReqPerm("odm:project:export"), odm.ProjectExport)
	m.Get("/odm/projects/new", reqSignIn, odm.ReqPerm("odm:project:add"), odm.ProjectNew)
	m.Post("/odm/projects", reqSignIn, odm.ReqPerm("odm:project:add"), odm.ProjectCreate)
	m.Get("/odm/projects/{id}", reqSignIn, odm.ProjectDetail)
	m.Post("/odm/projects/{id}/team/add", reqSignIn, odm.ProjectTeamPeopleAdd)
	m.Post("/odm/projects/{id}/team/{userID}/remove", reqSignIn, odm.ProjectTeamPersonRemove)
	m.Get("/odm/projects/{id}/edit", reqSignIn, odm.ReqPerm("odm:project:edit"), odm.ProjectEdit)
	m.Post("/odm/projects/{id}/edit", reqSignIn, odm.ReqPerm("odm:project:edit"), odm.ProjectUpdate)
	m.Post("/odm/projects/{id}/owner", reqSignIn, odm.ReqPerm("odm:project:owner-change"), odm.ProjectOwnerUpdate)
	m.Post("/odm/projects/batch/owner", reqSignIn, odm.ReqPerm("odm:project:owner-change"), odm.ProjectBatchOwner)
	// Person picker of the owner change dialogs: active, sign-in allowed staff only.
	m.Get("/odm/people/search", reqSignIn, odm.StaffSearch)
	// The organization user page moved back to /-/admin/users; keep a redirect
	// from the short-lived /odm/org-users address.
	m.Get("/odm/org-users", reqSignIn, odm.OrgUsersLegacyRedirect)
	m.Get("/odm/work-items", reqSignIn, odm.RequirementList)
	m.Get("/odm/work-items/export", reqSignIn, odm.ReqPerm("odm:requirement:export"), odm.RequirementExport)
	m.Post("/odm/work-items/export", reqSignIn, odm.ReqPerm("odm:requirement:export"), odm.RequirementExport)
	m.Get("/odm/work-items/new", reqSignIn, odm.ReqPerm("odm:requirement:add"), odm.RequirementNew)
	m.Post("/odm/work-items", reqSignIn, odm.ReqPerm("odm:requirement:add"), odm.RequirementCreate)
	m.Get("/odm/work-items/{id}", reqSignIn, odm.RequirementDetail)
	m.Get("/odm/work-items/{id}/attachments/{attachmentID}", reqSignIn, odm.RequirementAttachmentDownload)
	m.Get("/odm/work-items/{id}/edit", reqSignIn, odm.ReqPerm("odm:requirement:edit"), odm.RequirementEdit)
	m.Post("/odm/work-items/{id}/edit", reqSignIn, odm.ReqPerm("odm:requirement:edit"), odm.RequirementUpdate)
	m.Post("/odm/work-items/{id}/followups", reqSignIn, odm.ReqPerm("odm:requirement:followup-add"), odm.RequirementFollowupCreate)
	m.Post("/odm/work-items/{id}/leads", reqSignIn, odm.ReqPerm("odm:requirement:lead-link"), odm.RequirementLeadLink)
	m.Post("/odm/work-items/{id}/leads/{lead_id}/unlink", reqSignIn, odm.ReqPerm("odm:requirement:lead-link"), odm.RequirementLeadUnlink)
	m.Get("/odm/requirements", reqSignIn, odm.RequirementList)
	m.Get("/odm/requirements/new", reqSignIn, odm.ReqPerm("odm:requirement:add"), odm.RequirementNew)
	m.Post("/odm/requirements", reqSignIn, odm.ReqPerm("odm:requirement:add"), odm.RequirementCreate)
	m.Get("/odm/requirements/{id}", reqSignIn, odm.RequirementDetail)
	m.Get("/odm/requirements/{id}/attachments/{attachmentID}", reqSignIn, odm.RequirementAttachmentDownload)
	m.Get("/odm/requirements/{id}/edit", reqSignIn, odm.ReqPerm("odm:requirement:edit"), odm.RequirementEdit)
	m.Post("/odm/requirements/{id}/edit", reqSignIn, odm.ReqPerm("odm:requirement:edit"), odm.RequirementUpdate)
	m.Post("/odm/requirements/{id}/followups", reqSignIn, odm.ReqPerm("odm:requirement:followup-add"), odm.RequirementFollowupCreate)
	m.Post("/odm/requirements/{id}/leads", reqSignIn, odm.ReqPerm("odm:requirement:lead-link"), odm.RequirementLeadLink)
	m.Post("/odm/requirements/{id}/leads/{lead_id}/unlink", reqSignIn, odm.ReqPerm("odm:requirement:lead-link"), odm.RequirementLeadUnlink)
	m.Get("/odm/orders", reqSignIn, odm.OrderList)
	m.Get("/odm/orders/export", reqSignIn, odm.ReqPerm("odm:order:export"), odm.OrderExport)
	m.Post("/odm/orders/export", reqSignIn, odm.ReqPerm("odm:order:export"), odm.OrderExport)
	m.Get("/odm/leads", reqSignIn, odm.LeadList)
	m.Get("/odm/leads/new", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadNew)
	m.Post("/odm/leads", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadCreate)
	// T34: lead creation drafts and their initial work items (odm:lead:add).
	m.Get("/odm/leads/drafts", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadDraftList)
	m.Post("/odm/leads/drafts", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadDraftSave)
	m.Get("/odm/leads/drafts/{draft_id}", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadDraftEdit)
	m.Post("/odm/leads/drafts/{draft_id}", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadDraftSave)
	m.Post("/odm/leads/drafts/{draft_id}/delete", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadDraftDelete)
	m.Get("/odm/leads/drafts/{draft_id}/items/{key}", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadDraftItemEdit)
	m.Post("/odm/leads/drafts/{draft_id}/items/{key}", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadDraftItemSave)
	m.Post("/odm/leads/drafts/{draft_id}/items/{key}/delete", reqSignIn, odm.ReqPerm("odm:lead:add"), odm.LeadDraftItemDelete)
	m.Get("/odm/leads/{id}", reqSignIn, odm.LeadDetail)
	m.Get("/odm/ai-assistant/business-review", reqSignIn, odm.AIBusinessReviewPage)
	m.Post("/odm/ai-assistant/business-review/preview", reqSignIn, odm.AIBusinessReviewPreview)
	m.Post("/odm/ai-assistant/business-review/confirm", reqSignIn, odm.AIBusinessReviewConfirm)
	m.Get("/odm/leads/{id}/edit", reqSignIn, odm.ReqPerm("odm:lead:edit"), odm.LeadEdit)
	m.Post("/odm/leads/{id}/edit", reqSignIn, odm.ReqPerm("odm:lead:edit"), odm.LeadUpdate)
	m.Get("/odm/leads/{id}/match-product", reqSignIn, odm.ReqPerm("odm:lead:edit"), odm.LeadProductMatch)
	m.Post("/odm/leads/{id}/match-product", reqSignIn, odm.ReqPerm("odm:lead:edit"), odm.LeadProductMatchSave)
	m.Post("/odm/leads/{id}/followups", reqSignIn, odm.LeadFollowupCreate)
	m.Get("/odm/leads/{id}/attachments/{attachment_id}", reqSignIn, odm.LeadAttachmentDownload)
	m.Post("/odm/leads/{id}/delete", reqSignIn, odm.ReqPerm("odm:lead:delete"), odm.LeadDelete)
	m.Post("/odm/leads/batch/delete", reqSignIn, odm.ReqPerm("odm:lead:delete"), odm.LeadBatchDelete)
	m.Post("/odm/leads/batch/owner", reqSignIn, odm.ReqPerm("odm:lead:owner-change"), odm.LeadBatchOwner)
	m.Post("/odm/leads/{id}/owner", reqSignIn, odm.ReqPerm("odm:lead:owner-change"), odm.LeadOwnerUpdate)
	m.Get("/odm/leads/export", reqSignIn, odm.ReqPerm("odm:lead:export"), odm.LeadExport)
	m.Post("/odm/leads/export", reqSignIn, odm.ReqPerm("odm:lead:export"), odm.LeadExport)
	m.Post("/odm/leads/{id}/requirements", reqSignIn, odm.ReqPerm("odm:lead:requirement-link"), odm.LeadRequirementLink)
	m.Post("/odm/leads/{id}/requirements/{requirement_id}/unlink", reqSignIn, odm.ReqPerm("odm:lead:requirement-link"), odm.LeadRequirementUnlink)
	// Stage switching is owned by the opportunity owner, not a role-level button grant.
	m.Post("/odm/projects/{id}/advance", reqSignIn, odm.ProjectAdvance)
	m.Post("/odm/projects/{id}/attachments", reqSignIn, odm.ReqPerm("odm:project:attachment-upload"), odm.ProjectAttachmentCreate)
	m.Get("/odm/projects/{id}/attachments/{attachmentID}", reqSignIn, odm.ProjectAttachmentDownload)
	m.Post("/odm/leads/{id}/orders", reqSignIn, odm.ReqPerm("odm:project:order-add"), odm.LeadOrderCreate)
	m.Get("/odm/projects/{id}/orders/{order_id}", reqSignIn, odm.ProjectOrderDetail)
	m.Get("/odm/projects/{id}/orders/{order_id}/print", reqSignIn, odm.ReqPerm("odm:project:order-print"), odm.PrintDocument("project_order"))
	m.Post("/odm/projects/{id}/orders/{order_id}/edit", reqSignIn, odm.ReqPerm("odm:project:order-edit"), odm.ProjectOrderUpdate)
	m.Post("/odm/projects/{id}/orders/{order_id}/lines", reqSignIn, odm.ReqPerm("odm:project:order-edit"), odm.ProjectOrderLineSave)
	m.Post("/odm/projects/{id}/orders/{order_id}/lines/{line_id}", reqSignIn, odm.ReqPerm("odm:project:order-edit"), odm.ProjectOrderLineSave)
	m.Post("/odm/projects/{id}/orders/{order_id}/shipment-plans", reqSignIn, odm.ReqPerm("odm:project:order-edit"), odm.ProjectOrderShipmentPlanSave)
	m.Post("/odm/projects/{id}/orders/{order_id}/shipment-plans/{plan_id}", reqSignIn, odm.ReqPerm("odm:project:order-edit"), odm.ProjectOrderShipmentPlanSave)
	m.Post("/odm/projects/{id}/orders/{order_id}/deliveries", reqSignIn, odm.ReqPerm("odm:project:order-delivery"), odm.ProjectOrderDeliveryCreate)
	m.Post("/odm/projects/{id}/orders/{order_id}/payments", reqSignIn, odm.ReqPerm("odm:project:order-payment"), odm.ProjectOrderPaymentCreate)
	m.Post("/odm/projects/{id}/products", reqSignIn, odm.ProjectProductAdd)
	m.Post("/odm/projects/{id}/products/{product_id}/remove", reqSignIn, odm.ReqPerm("odm:project:product-remove"), odm.ProjectProductRemove)
	m.Post("/odm/projects/{id}/logs", reqSignIn, odm.ReqPerm("odm:project:log-add"), odm.ProjectLogCreate)
	m.Get("/odm/projects/{id}/logs/{log_id}/attachments/{attachment_id}", reqSignIn, odm.ProjectLogAttachment)
	m.Post("/odm/projects/{id}/milestones", reqSignIn, odm.ReqPerm("odm:project:milestone-add"), odm.ProjectMilestoneCreate)
	m.Post("/odm/projects/{id}/milestones/{milestone_id}/complete", reqSignIn, odm.ReqPerm("odm:project:milestone-complete"), odm.ProjectMilestoneComplete)
	m.Get("/odm/materials", reqSignIn, odm.FrontMaterialList)
	m.Post("/odm/materials/batch/status", reqSignIn, odm.ReqPerm("odm:material:status"), odm.MaterialBatchStatus)
	m.Post("/odm/materials/batch/delete", reqSignIn, odm.ReqPerm("odm:material:delete"), odm.MaterialBatchDelete)
	m.Get("/odm/materials/export", reqSignIn, odm.ReqPerm("odm:material:export"), odm.MaterialExport)
	m.Post("/odm/materials/export", reqSignIn, odm.ReqPerm("odm:material:export"), odm.MaterialExport)
	m.Get("/odm/materials/import", reqSignIn, odm.ReqPerm("odm:material:import"), odm.MaterialImportPage)
	m.Get("/odm/materials/import/template", reqSignIn, odm.ReqPerm("odm:material:import"), odm.MaterialImportTemplate)
	m.Post("/odm/materials/import", reqSignIn, odm.ReqPerm("odm:material:import"), odm.MaterialImportRun)
	m.Post("/odm/materials/import/ai-preview", reqSignIn, odm.ReqPerm("odm:material:import"), odm.MaterialAIImportPreview)
	m.Get("/odm/materials/products/{id}", reqSignIn, odm.FrontCatalogProductDetail)
	m.Get("/odm/material-files/{attachmentID}", reqSignIn, odm.MaterialFileDownload)
	m.Get("/odm/material-media/{attachmentID}", reqSignIn, odm.MaterialMediaView)
	m.Get("/odm/material-media/{attachmentID}/thumb", reqSignIn, odm.MaterialMediaThumb)
	m.Get("/odm/inquiries/{inquiryID}", reqSignIn, odm.MaterialInquiryDetail)
	m.Post("/odm/inquiries/{inquiryID}/status", reqSignIn, odm.ReqPerm("odm:material:inquiry-close"), odm.MaterialInquiryUpdate)
	m.Post("/odm/inquiries/{inquiryID}/suppliers/{supplierID}/quotes", reqSignIn, odm.ReqPerm("odm:material:inquiry-quote"), odm.MaterialQuoteCreate)
	m.Post("/odm/inquiries/{inquiryID}/suppliers", reqSignIn, odm.ReqPerm("odm:material:inquiry-quote"), odm.MaterialInquirySupplierAdd)
	m.Post("/odm/inquiries/{inquiryID}/effective-quote", reqSignIn, odm.ReqPerm("odm:material:inquiry-quote"), odm.MaterialInquiryEffective)
	m.Get("/odm/materials/new", reqSignIn, odm.ReqPerm("odm:material:add"), odm.FrontMaterialForm)
	m.Post("/odm/materials/new", reqSignIn, odm.ReqPerm("odm:material:add"), odm.FrontMaterialSave)
	m.Get("/odm/materials/{id}/edit", reqSignIn, odm.ReqPerm("odm:material:edit"), odm.FrontMaterialForm)
	m.Post("/odm/materials/{id}/edit", reqSignIn, odm.ReqPerm("odm:material:edit"), odm.FrontMaterialSave)
	m.Post("/odm/materials/{id}/album", reqSignIn, odm.ReqPerm("odm:material:album-edit"), odm.MaterialAlbumUpload)
	m.Post("/odm/materials/{id}/album/{attachmentID}/cover", reqSignIn, odm.ReqPerm("odm:material:album-edit"), odm.MaterialAlbumCover)
	m.Post("/odm/materials/{id}/album/{attachmentID}/caption", reqSignIn, odm.ReqPerm("odm:material:album-edit"), odm.MaterialAlbumCaption)
	m.Post("/odm/materials/{id}/album/{attachmentID}/delete", reqSignIn, odm.ReqPerm("odm:material:album-delete"), odm.MaterialAlbumDelete)
	m.Get("/odm/products/{productID}/materials/new", reqSignIn, odm.ReqPerm("odm:product:material-add"), odm.FrontMaterialForm)
	m.Post("/odm/products/{productID}/materials/new", reqSignIn, odm.ReqPerm("odm:product:material-add"), odm.FrontMaterialSave)
	m.Get("/odm/products/{id}/workspaces", reqSignIn, odm.ProductWorkspaceHistory)
	m.Get("/odm/products/{id}/workspaces/{workspaceID}", reqSignIn, odm.ProductWorkspaceDetail)
	m.Post("/odm/products/{id}/workspace/materials/cancel", reqSignIn, odm.ReqPerm("odm:product:workspace-edit"), odm.WorkspaceMaterialCancel)
	m.Post("/odm/products/{id}/workspace/task", reqSignIn, odm.ReqPerm("odm:product:workspace-edit"), odm.WorkspaceTaskLink)
	m.Get("/odm/materials/{id}", reqSignIn, odm.FrontMaterialDetail)
	m.Post("/odm/materials/{id}/status", reqSignIn, odm.ReqPerm("odm:material:status"), odm.MaterialUpdateStatus)
	m.Post("/odm/materials/{id}/delete", reqSignIn, odm.ReqPerm("odm:material:delete"), odm.MaterialDelete)
	m.Get("/odm/customers", reqSignIn, odm.FrontCustomerList)
	m.Post("/odm/customers/batch/delete", reqSignIn, odm.ReqPerm("odm:customer:delete"), odm.CustomerBatchDelete)
	m.Post("/odm/customers/batch/status", reqSignIn, odm.ReqPerm("odm:customer:status"), odm.CustomerBatchStatus)
	m.Post("/odm/customers/batch/owner", reqSignIn, odm.ReqPerm("odm:customer:owner-change"), odm.CustomerBatchOwner)
	m.Get("/odm/customers/export", reqSignIn, odm.ReqPerm("odm:customer:export"), odm.CustomerExport)
	m.Post("/odm/customers/export", reqSignIn, odm.ReqPerm("odm:customer:export"), odm.CustomerExport)
	m.Get("/odm/customers/import", reqSignIn, odm.ReqPerm("odm:customer:import"), odm.CustomerImportPage)
	m.Get("/odm/customers/import/template", reqSignIn, odm.ReqPerm("odm:customer:import"), odm.CustomerImportTemplate)
	m.Post("/odm/customers/import", reqSignIn, odm.ReqPerm("odm:customer:import"), odm.CustomerImportRun)
	m.Post("/odm/customers/import/ai-preview", reqSignIn, odm.ReqPerm("odm:customer:import"), odm.CustomerAIImportPreview)
	m.Post("/odm/list-columns/{code}", reqSignIn, odm.ListColumnsSave)
	m.Post("/odm/list-page-size/{code}", reqSignIn, odm.ListPageSizeSave)
	m.Get("/odm/customers/search", reqSignIn, odm.CustomerSearchCandidates)
	m.Get("/odm/customers/new", reqSignIn, odm.ReqPerm("odm:customer:add"), odm.CustomerNew)
	m.Post("/odm/customers/new", reqSignIn, odm.ReqPerm("odm:customer:add"), odm.CustomerCreate)
	m.Get("/odm/customers/{id}/edit", reqSignIn, odm.ReqPerm("odm:customer:edit"), odm.CustomerEdit)
	m.Post("/odm/customers/{id}/edit", reqSignIn, odm.ReqPerm("odm:customer:edit"), odm.CustomerUpdate)
	m.Post("/odm/customers/{id}/status", reqSignIn, odm.ReqPerm("odm:customer:status"), odm.CustomerUpdateStatus)
	m.Post("/odm/customers/{id}/delete", reqSignIn, odm.ReqPerm("odm:customer:delete"), odm.CustomerDelete)
	m.Get("/odm/customers/{id}", reqSignIn, odm.FrontCustomerDetail)
	m.Post("/odm/customers/{id}/owner", reqSignIn, odm.ReqPerm("odm:customer:owner-change"), odm.CustomerOwnerUpdate)
	m.Post("/odm/customers/{id}/team/members", reqSignIn, odm.ReqPerm("odm:customer:team-manage"), odm.CustomerTeamMemberAdd)
	m.Post("/odm/customers/{id}/team/members/{user_id}/remove", reqSignIn, odm.ReqPerm("odm:customer:team-manage"), odm.CustomerTeamMemberRemove)
	m.Post("/odm/customers/{id}/contacts", reqSignIn, odm.ReqPerm("odm:customer:contact-manage"), odm.CustomerContactCreate)
	m.Post("/odm/customers/{id}/contacts/{contact_id}", reqSignIn, odm.ReqPerm("odm:customer:contact-manage"), odm.CustomerContactUpdate)
	m.Post("/odm/customers/{id}/contacts/{contact_id}/primary", reqSignIn, odm.ReqPerm("odm:customer:contact-manage"), odm.CustomerContactSetPrimary)
	m.Post("/odm/customers/{id}/contacts/{contact_id}/delete", reqSignIn, odm.ReqPerm("odm:customer:contact-manage"), odm.CustomerContactDelete)

	// Brand library (customer-scoped master data)
	m.Get("/odm/brands", reqSignIn, odm.BrandList)
	m.Get("/odm/brands/export", reqSignIn, odm.ReqPerm("odm:brand:export"), odm.BrandExport)
	m.Post("/odm/brands/export", reqSignIn, odm.ReqPerm("odm:brand:export"), odm.BrandExport)
	m.Get("/odm/brands/new", reqSignIn, odm.ReqPerm("odm:brand:add"), odm.BrandNew)
	m.Post("/odm/brands", reqSignIn, odm.ReqPerm("odm:brand:add"), odm.BrandCreate)
	m.Post("/odm/brands/new", reqSignIn, odm.ReqPerm("odm:brand:add"), odm.BrandInlineCreate)
	m.Post("/odm/customers/{id}/brands", reqSignIn, odm.ReqPerm("odm:brand:add"), odm.CustomerBrandCreate)
	m.Get("/odm/brands/{id}", reqSignIn, odm.BrandDetail)
	m.Get("/odm/brands/{id}/edit", reqSignIn, odm.ReqPerm("odm:brand:edit"), odm.BrandEdit)
	m.Post("/odm/brands/{id}/edit", reqSignIn, odm.ReqPerm("odm:brand:edit"), odm.BrandUpdate)
	m.Post("/odm/brands/{id}/status", reqSignIn, odm.ReqPerm("odm:brand:status"), odm.BrandUpdateStatus)
	m.Post("/odm/brands/{id}/delete", reqSignIn, odm.ReqPerm("odm:brand:delete"), odm.BrandDelete)

	// Supplier and category master data (moved from the admin area)
	m.Get("/odm/suppliers", reqSignIn, odm.SupplierList)
	m.Get("/odm/suppliers/export", reqSignIn, odm.ReqPerm("odm:supplier:export"), odm.SupplierExport)
	m.Post("/odm/suppliers/export", reqSignIn, odm.ReqPerm("odm:supplier:export"), odm.SupplierExport)
	m.Get("/odm/suppliers/import", reqSignIn, odm.ReqPerm("odm:supplier:import"), odm.SupplierImportPage)
	m.Get("/odm/suppliers/import/template", reqSignIn, odm.ReqPerm("odm:supplier:import"), odm.SupplierImportTemplate)
	m.Post("/odm/suppliers/import", reqSignIn, odm.ReqPerm("odm:supplier:import"), odm.SupplierImportRun)
	m.Post("/odm/suppliers/import/ai-preview", reqSignIn, odm.ReqPerm("odm:supplier:import"), odm.SupplierAIImportPreview)
	m.Get("/odm/suppliers/new", reqSignIn, odm.ReqPerm("odm:supplier:add"), odm.SupplierNew)
	m.Post("/odm/suppliers/new", reqSignIn, odm.ReqPerm("odm:supplier:add"), odm.SupplierCreate)
	m.Get("/odm/suppliers/{id}/edit", reqSignIn, odm.ReqPerm("odm:supplier:edit"), odm.SupplierEdit)
	m.Post("/odm/suppliers/{id}/edit", reqSignIn, odm.ReqPerm("odm:supplier:edit"), odm.SupplierUpdate)
	m.Post("/odm/suppliers/{id}/status", reqSignIn, odm.ReqPerm("odm:supplier:status"), odm.SupplierUpdateStatus)
	m.Post("/odm/suppliers/{id}/delete", reqSignIn, odm.ReqPerm("odm:supplier:delete"), odm.SupplierDelete)
	m.Get("/odm/material-categories", reqSignIn, odm.CategoryList)
	m.Get("/odm/material-categories/export", reqSignIn, odm.ReqPerm("odm:category:export"), odm.CategoryExport)
	m.Post("/odm/material-categories/export", reqSignIn, odm.ReqPerm("odm:category:export"), odm.CategoryExport)
	m.Get("/odm/material-categories/new", reqSignIn, odm.ReqPerm("odm:category:add"), odm.CategoryNew)
	m.Post("/odm/material-categories/new", reqSignIn, odm.ReqPerm("odm:category:add"), odm.CategoryCreate)
	m.Get("/odm/material-categories/{id}/edit", reqSignIn, odm.ReqPerm("odm:category:edit"), odm.CategoryEdit)
	m.Post("/odm/material-categories/{id}/edit", reqSignIn, odm.ReqPerm("odm:category:edit"), odm.CategoryUpdate)
	m.Post("/odm/material-categories/{id}/status", reqSignIn, odm.ReqPerm("odm:category:status"), odm.CategoryUpdateStatus)

	// Business configuration pages (system group, moved from the admin area).
	// Access follows the menu and button grants; there is no admin check.
	m.Get("/odm/requirement-types", reqSignIn, odm.RequirementTypes)
	m.Post("/odm/requirement-types", reqSignIn, odm.ReqPerm("odm:requirement_type:save"), odm.RequirementTypeSave)
	m.Post("/odm/requirement-types/init-meiyuan-v1", reqSignIn, odm.ReqPerm("odm:requirement_type:init"), odm.RequirementTypeInitMeiyuanV1)
	m.Post("/odm/requirement-types/init-meiyuan-v2", reqSignIn, odm.ReqPerm("odm:requirement_type:init"), odm.RequirementTypeInitMeiyuanV2)
	m.Get("/odm/requirement-followup-types", reqSignIn, odm.RequirementFollowupTypes)
	m.Post("/odm/requirement-followup-types", reqSignIn, odm.ReqPerm("odm:requirement_followup_type:save"), odm.RequirementFollowupTypeSave)
	m.Get("/odm/task-types", reqSignIn, odm.AdminTaskTypes)
	m.Post("/odm/task-types", reqSignIn, odm.ReqPerm("odm:task_type:save"), odm.AdminTaskTypeSave)
	m.Get("/odm/schemas", reqSignIn, odm.AdminSchemaList)
	m.Post("/odm/schemas/initialize", reqSignIn, odm.ReqPerm("odm:schema:initialize"), odm.AdminSchemaInitialize)
	m.Get("/odm/schemas/{object_type}/{category_id}", reqSignIn, odm.AdminSchemaDetail)
	m.Post("/odm/schemas/{object_type}/{category_id}/drafts", reqSignIn, odm.ReqPerm("odm:schema:edit"), odm.AdminSchemaDraftCreate)
	m.Post("/odm/schemas/{object_type}/{category_id}/versions/{version}/save", reqSignIn, odm.ReqPerm("odm:schema:edit"), odm.AdminSchemaDraftSave)
	m.Post("/odm/schemas/{object_type}/{category_id}/versions/{version}/delete", reqSignIn, odm.ReqPerm("odm:schema:edit"), odm.AdminSchemaDraftDelete)
	m.Post("/odm/schemas/{object_type}/{category_id}/versions/{version}/preview", reqSignIn, odm.ReqPerm("odm:schema:edit"), odm.AdminSchemaPreview)
	m.Post("/odm/schemas/{object_type}/{category_id}/versions/{version}/publish", reqSignIn, odm.ReqPerm("odm:schema:publish"), odm.AdminSchemaPublish)
	m.Post("/odm/schemas/{object_type}/{category_id}/versions/{version}/status", reqSignIn, odm.ReqPerm("odm:schema:publish"), odm.AdminSchemaStatus)
	m.Post("/odm/schemas/{object_type}/{category_id}/versions/{version}/activate", reqSignIn, odm.ReqPerm("odm:schema:publish"), odm.AdminSchemaActivate)
	m.Get("/odm/process-templates", reqSignIn, odm.AdminProcessTemplateList)
	m.Get("/odm/process-templates/{type_id}", reqSignIn, odm.AdminProcessTemplateDetail)
	m.Post("/odm/process-templates/{type_id}/drafts", reqSignIn, odm.ReqPerm("odm:process_template:edit"), odm.AdminProcessTemplateDraftCreate)
	m.Post("/odm/process-templates/{type_id}/versions/{version}/save", reqSignIn, odm.ReqPerm("odm:process_template:edit"), odm.AdminProcessTemplateDraftSave)
	m.Post("/odm/process-templates/{type_id}/versions/{version}/delete", reqSignIn, odm.ReqPerm("odm:process_template:edit"), odm.AdminProcessTemplateDraftDelete)
	m.Post("/odm/process-templates/{type_id}/versions/{version}/publish", reqSignIn, odm.ReqPerm("odm:process_template:publish"), odm.AdminProcessTemplatePublish)
	m.Post("/odm/process-templates/{type_id}/versions/{version}/status", reqSignIn, odm.ReqPerm("odm:process_template:publish"), odm.AdminProcessTemplateStatus)
	m.Get("/odm/lead-stages", reqSignIn, odm.LeadStages)
	m.Post("/odm/lead-stages", reqSignIn, odm.ReqPerm("odm:lead_stage:save"), odm.LeadStageSave)
	m.Get("/odm/project-types", reqSignIn, odm.ProjectTypes)
	m.Post("/odm/project-types", reqSignIn, odm.ReqPerm("odm:project_type:save"), odm.ProjectTypeSave)
	m.Get("/odm/project-stages", reqSignIn, odm.ProjectStages)
	m.Post("/odm/project-stages", reqSignIn, odm.ReqPerm("odm:project_stage:edit"), odm.ProjectStageSave)
	m.Post("/odm/project-stages/{id}/delete", reqSignIn, odm.ReqPerm("odm:project_stage:edit"), odm.ProjectStageDelete)
	m.Post("/odm/project-stages/{id}/conditions", reqSignIn, odm.ReqPerm("odm:project_stage:edit"), odm.ProjectStageConditionCreate)
	m.Post("/odm/project-stages/{id}/conditions/{condition_id}/delete", reqSignIn, odm.ReqPerm("odm:project_stage:edit"), odm.ProjectStageConditionDelete)
	m.Post("/odm/project-stages/{id}/fields", reqSignIn, odm.ReqPerm("odm:project_stage:edit"), odm.ProjectStageFieldCreate)
	m.Post("/odm/project-stages/{id}/fields/{field_id}/delete", reqSignIn, odm.ReqPerm("odm:project_stage:edit"), odm.ProjectStageFieldDelete)
	m.Get("/odm/approval-flows", reqSignIn, odm.AdminApprovalFlowList)
	m.Get("/odm/print-templates", reqSignIn, odm.PrintTemplateList)
	m.Get("/odm/print-templates/new", reqSignIn, odm.ReqPerm("odm:print_template:add"), odm.PrintTemplateNew)
	m.Post("/odm/print-templates/new", reqSignIn, odm.ReqPerm("odm:print_template:add"), odm.PrintTemplateSave)
	m.Get("/odm/print-templates/{id}/edit", reqSignIn, odm.ReqPerm("odm:print_template:edit"), odm.PrintTemplateEdit)
	m.Post("/odm/print-templates/{id}/edit", reqSignIn, odm.ReqPerm("odm:print_template:edit"), odm.PrintTemplateSave)
	m.Get("/odm/print-templates/{id}/preview", reqSignIn, odm.PrintTemplatePreview)
	m.Post("/odm/print-templates/{id}/status", reqSignIn, odm.ReqPerm("odm:print_template:status"), odm.PrintTemplateStatus)
	m.Post("/odm/print-templates/{id}/delete", reqSignIn, odm.ReqPerm("odm:print_template:delete"), odm.PrintTemplateDelete)
	m.Get("/odm/approval-flows/new", reqSignIn, odm.ReqPerm("odm:approval_flow:add"), odm.AdminApprovalFlowNew)
	m.Post("/odm/approval-flows/new", reqSignIn, odm.ReqPerm("odm:approval_flow:add"), odm.AdminApprovalFlowCreate)
	m.Post("/odm/approval-flows/{id}/status", reqSignIn, odm.ReqPerm("odm:approval_flow:status"), odm.AdminApprovalFlowStatus)
	m.Get("/odm/tasks", reqSignIn, odm.FrontTaskList)
	m.Post("/odm/tasks/batch/assign", reqSignIn, odm.ReqPerm("odm:task:assign"), odm.TaskBatchAssign)
	m.Get("/odm/tasks/export", reqSignIn, odm.ReqPerm("odm:task:export"), odm.TaskExport)
	m.Post("/odm/tasks/export", reqSignIn, odm.ReqPerm("odm:task:export"), odm.TaskExport)
	m.Get("/odm/tasks/new", reqSignIn, odm.ReqPerm("odm:task:add"), odm.TaskNew)
	m.Post("/odm/tasks", reqSignIn, odm.ReqPerm("odm:task:add"), odm.TaskCreate)
	m.Get("/odm/tasks/{id}/edit", reqSignIn, odm.ReqPerm("odm:task:edit"), odm.TaskEdit)
	m.Post("/odm/tasks/{id}", reqSignIn, odm.ReqPerm("odm:task:edit"), odm.TaskUpdate)
	m.Get("/odm/tasks/{id}/assign", reqSignIn, odm.ReqPerm("odm:task:assign"), odm.TaskAssignView)
	m.Post("/odm/tasks/{id}/assign", reqSignIn, odm.ReqPerm("odm:task:assign"), odm.TaskAssign)
	m.Post("/odm/tasks/{id}/complete", reqSignIn, odm.ReqPerm("odm:task:complete"), odm.TaskComplete)
	m.Post("/odm/tasks/{id}/cancel", reqSignIn, odm.ReqPerm("odm:task:cancel"), odm.TaskCancel)
	m.Post("/odm/tasks/{id}/release", reqSignIn, odm.ReqPerm("odm:task:release"), odm.TaskRelease)
	m.Post("/odm/tasks/{id}/inquiry/start", reqSignIn, odm.ReqPerm("odm:material:inquiry-quote"), odm.TaskStartMaterialInquiry)
	m.Post("/odm/tasks/{id}/issues", reqSignIn, odm.ReqPerm("odm:task:issue-create"), odm.TaskIssueCreate)
	m.Get("/odm/tasks/{id}", reqSignIn, odm.TaskDetail)

	m.Get("/odm/products", reqSignIn, odm.ProductList)
	m.Get("/odm/products/export", reqSignIn, odm.ReqPerm("odm:product:export"), odm.ProductExport)
	m.Post("/odm/products/export", reqSignIn, odm.ReqPerm("odm:product:export"), odm.ProductExport)
	// Compatibility for the original upgrade product picker.
	m.Get("/odm/products/versions/new", reqSignIn, odm.ReqPerm("odm:product:add"), odm.ProductVersionLegacyNew)
	// 产品创建与演进统一入口
	m.Get("/odm/products/new",
		reqSignIn,
		odm.ReqPerm("odm:product:add"),
		odm.ProductWizard,
	)

	m.Post("/odm/products",
		reqSignIn,
		odm.ReqPerm("odm:product:add"),
		odm.ProductCreate,
	)

	// 产品升级：基于正式发布版本创建新研发版本
	m.Get(
		"/odm/products/{id}/versions/new",
		reqSignIn,
		odm.ReqPerm("odm:product:add"),
		odm.ProductVersionFromReleaseNew,
	)

	m.Post(
		"/odm/products/{id}/versions",
		reqSignIn,
		odm.ReqPerm("odm:product:add"),
		odm.ProductVersionFromReleaseCreate,
	)

	// 产品复制：沿用新建产品权限。旧地址仅跳转，不再隐式执行工程派生。
	m.Get("/odm/products/{id}/copy", reqSignIn, odm.ReqPerm("odm:product:add"), odm.ProductCopyNew)
	m.Post("/odm/products/{id}/copy", reqSignIn, odm.ReqPerm("odm:product:add"), odm.ProductCopyCreate)
	m.Get("/odm/products/{id}/derive", reqSignIn, odm.ReqPerm("odm:product:add"), odm.ProductCopyLegacy)
	m.Post("/odm/products/{id}/derive", reqSignIn, odm.ReqPerm("odm:product:add"), odm.ProductCopyLegacy)

	// 产品详情
	m.Get("/odm/products/{id}/files/raw", reqSignIn, odm.ProductFileDownload)
	m.Get("/odm/products/{id}",
		reqSignIn,
		odm.ProductDetail,
	)
	m.Get("/odm/products/{id}/edit",
		reqSignIn,
		odm.ReqPerm("odm:product:edit"),
		odm.ProductEdit,
	)
	m.Post("/odm/products/{id}/edit",
		reqSignIn,
		odm.ReqPerm("odm:product:edit"),
		odm.ProductUpdate,
	)
	m.Get("/odm/products/{id}/versions/{version_id}/edit", reqSignIn, odm.ReqPerm("odm:product:version-edit"), odm.ProductVersionEdit)
	m.Post("/odm/products/{id}/versions/{version_id}/edit", reqSignIn, odm.ReqPerm("odm:product:version-edit"), odm.ProductVersionUpdate)
	m.Post("/odm/products/{id}/start-development", reqSignIn, odm.ReqPerm("odm:product:start-development"), odm.ProductStartDevelopment)
	m.Post("/odm/products/{id}/versions/{version_id}/confirm", reqSignIn, odm.ReqPerm("odm:product:confirm-scheme"), odm.ProductSchemeConfirm)
	m.Post("/odm/products/{id}/versions/{version_id}/start-development", reqSignIn, odm.ReqPerm("odm:product:start-scheme-development"), odm.ProductSchemeStartDevelopment)
	m.Post("/odm/products/{id}/versions/{version_id}/price-tiers", reqSignIn, odm.ReqPerm("odm:product:price-tier"), odm.ProductPriceTierAdd)
	m.Post("/odm/products/{id}/versions/{version_id}/price-tiers/{tier_id}/delete", reqSignIn, odm.ReqPerm("odm:product:price-tier"), odm.ProductPriceTierDelete)
	m.Get("/odm/products/{id}/changes", reqSignIn, odm.ProductChangeHistory)
	m.Get("/odm/products/{id}/changes/{sha}", reqSignIn, odm.ProductChangeDetail)

	// 产品工程资料待提交工作区
	m.Get("/odm/products/{id}/workspace",
		reqSignIn,
		odm.CommitWorkspace,
	)

	m.Post("/odm/products/{id}/workspace/recover",
		reqSignIn,
		odm.ReqPerm("odm:product:workspace-edit"),
		odm.RecoverWorkspacePost,
	)

	m.Post("/odm/products/{id}/workspace/reprepare",
		reqSignIn,
		odm.ReqPerm("odm:product:workspace-edit"),
		odm.ReprepareWorkspacePost,
	)

	m.Post("/odm/products/{id}/workspace/upload",
		reqSignIn,
		odm.ReqPerm("odm:product:workspace-edit"),
		odm.UploadWorkspaceFile,
	)

	m.Get("/odm/products/{id}/commit",
		reqSignIn,
		odm.ReqPerm("odm:product:commit"),
		odm.CommitForm,
	)

	m.Post("/odm/products/{id}/commit",
		reqSignIn,
		odm.ReqPerm("odm:product:commit"),
		odm.CommitFormPost,
	)

	m.Post("/odm/products/{id}/workspace/delete",
		reqSignIn,
		odm.ReqPerm("odm:product:workspace-edit"),
		odm.DeleteWorkspaceFile,
	)

	m.Post("/odm/products/{id}/workspace/remove",
		reqSignIn,
		odm.ReqPerm("odm:product:workspace-edit"),
		odm.RemoveWorkspaceFileChange,
	)

	// BOM management
	m.Get("/odm/products/{id}/bom/material-fields", reqSignIn, odm.ReqPerm("odm:product:bom-edit"), odm.ReqPerm("odm:product:material-add"), odm.BOMMaterialFields)
	m.Post("/odm/products/{id}/bom/create",
		reqSignIn,
		odm.ReqPerm("odm:product:bom-edit"),
		odm.BOMCreate,
	)

	m.Post("/odm/products/{id}/bom/{bom_id}/update",
		reqSignIn,
		odm.ReqPerm("odm:product:bom-edit"),
		odm.BOMUpdate,
	)

	m.Post("/odm/products/{id}/bom/{bom_id}/delete",
		reqSignIn,
		odm.ReqPerm("odm:product:bom-edit"),
		odm.BOMDelete,
	)

	m.Post("/odm/products/{id}/bom/changes/{record_id}/cancel",
		reqSignIn,
		odm.ReqPerm("odm:product:bom-edit"),
		odm.BOMChangeCancel,
	)

	// ODM Product Release
	m.Post(
		"/odm/products/{id}/releases",
		reqSignIn,
		odm.ReqPerm("odm:product:release-create"),
		odm.ProductReleaseCreate,
	)

	m.Post(
		"/odm/products/{id}/releases/{release_id}/approve",
		reqSignIn,
		odm.ReqPerm("odm:product:release-approve"),
		odm.ProductReleaseApprove,
	)

	m.Post(
		"/odm/products/{id}/releases/{release_id}/reject",
		reqSignIn,
		odm.ReqPerm("odm:product:release-approve"),
		odm.ProductReleaseReject,
	)

	m.Get("/sitemap.xml", sitemapEnabled, optExploreSignIn, HomeSitemap)
	m.Group("/.well-known", func() {
		m.Get("/openid-configuration", auth.OIDCWellKnown)
		m.Group("", func() {
			m.Get("/nodeinfo", NodeInfoLinks)
			m.Get("/webfinger", WebfingerQuery)
		}, federationEnabled)
		m.Get("/change-password", func(ctx *context.Context) {
			ctx.Redirect(setting.AppSubURL + "/user/settings/account")
		})
		m.Get("/passkey-endpoints", passkeyEndpoints)
		m.Get("/terraform.json", packagesEnabled, tfmodule.ServiceDiscovery)
		m.Methods("GET, HEAD", "/*", public.FileHandlerFunc())
	}, optionsCorsHandler())

	m.Post("/-/markup", reqSignIn, web.Bind[*structs.MarkupOption](), misc.Markup)
	m.Post("/-/web-banner/dismiss", misc.WebBannerDismiss)
	m.Get("/-/web-theme/list", misc.WebThemeList)
	m.Post("/-/web-theme/apply", crossOriginProtect, misc.WebThemeApply)

	m.Group("/explore", func() {
		m.Get("", func(ctx *context.Context) {
			ctx.Redirect(setting.AppSubURL + "/explore/repos")
		})
		m.Get("/repos", explore.Repos)
		m.Get("/repos/sitemap-{idx}.xml", sitemapEnabled, explore.Repos)
		m.Get("/users", explore.Users)
		m.Get("/users/sitemap-{idx}.xml", sitemapEnabled, explore.Users)
		m.Get("/organizations", explore.Organizations)
		m.Get("/code", func(ctx *context.Context) {
			if unit.TypeCode.UnitGlobalDisabled() {
				ctx.NotFound()
				return
			}
		}, explore.Code)
		m.Get("/topics/search", explore.TopicSearch)
	}, optExploreSignIn)

	m.Group("/issues", func() {
		m.Get("", user.Issues)
		m.Get("/search", repo.SearchGlobalIssues)
	}, reqSignIn)

	m.Get("/pulls", reqSignIn, user.Pulls)
	m.Get("/milestones", reqSignIn, reqMilestonesDashboardPageEnabled, user.Milestones)

	// ***** START: User *****
	// "user/login" doesn't need signOut, then logged-in users can still access this route for redirection purposes by "/user/login?redirec_to=..."
	m.Get("/user/login", auth.SignIn)
	m.Group("/user", func() {
		m.Post("/login", web.Bind[*forms.SignInForm](), auth.SignInPost)
		m.Get("/login/dingtalk", auth.DingTalkSignIn)
		m.Get("/login/dingtalk/callback", auth.DingTalkSignInCallback)
		m.Get("/sign_up", auth.SignUp)
		m.Post("/sign_up", web.Bind[*forms.RegisterForm](), auth.SignUpPost)
		m.Get("/link_account", auth.LinkAccount)
		m.Post("/link_account_signin", web.Bind[*forms.SignInForm](), auth.LinkAccountPostSignIn)
		m.Post("/link_account_signup", web.Bind[*forms.RegisterForm](), auth.LinkAccountPostRegister)
		m.Group("/two_factor", func() {
			m.Get("", auth.TwoFactor)
			m.Post("", web.Bind[*forms.TwoFactorAuthForm](), auth.TwoFactorPost)
			m.Get("/scratch", auth.TwoFactorScratch)
			m.Post("/scratch", web.Bind[*forms.TwoFactorScratchAuthForm](), auth.TwoFactorScratchPost)
		})
		m.Group("/webauthn", func() {
			m.Get("", auth.WebAuthn)
			m.Get("/passkey/assertion", auth.WebAuthnPasskeyAssertion)
			m.Post("/passkey/login", auth.WebAuthnPasskeyLogin)
			m.Get("/assertion", auth.WebAuthnLoginAssertion)
			m.Post("/assertion", auth.WebAuthnLoginAssertionPost)
		})
	}, reqSignOut)

	m.Get("/-/ws", routing.MarkLongPolling(), gitea_websocket.Serve)

	m.Group("/login/oauth", func() {
		m.Group("", func() {
			m.Get("/authorize", web.Bind[*forms.AuthorizationForm](), auth.AuthorizeOAuth)
			m.Post("/grant", web.Bind[*forms.GrantApplicationForm](), auth.GrantApplicationOAuth)
			// TODO manage redirection
			m.Post("/authorize", web.Bind[*forms.AuthorizationForm](), auth.AuthorizeOAuth)
		}, reqSignIn)

		m.Group("", func() {
			m.Methods("GET, POST, OPTIONS", "/userinfo", auth.InfoOAuth)
			m.Methods("POST, OPTIONS", "/access_token", web.Bind[*forms.AccessTokenForm](), auth.AccessTokenOAuth)
			m.Methods("GET, OPTIONS", "/keys", auth.OIDCKeys)
			m.Methods("POST, OPTIONS", "/introspect", web.Bind[*forms.IntrospectTokenForm](), auth.IntrospectOAuth)
		}, optionsCorsHandler(), webAuth.AllowOAuth2, optSignInFromAnyOrigin)
	}, oauth2Enabled)

	m.Group("/user/settings", func() {
		m.Group("/mail", func() {
			m.Get("", user_setting.MailList)
			m.Get("/accounts", user_setting.MailAccounts)
			m.Get("/run-logs", user_setting.MailRequirementRuns)
			m.Post("/accounts/{id}/requirement-automation", user_setting.MailConversionRetired)
			m.Post("/accounts", user_setting.MailAccountSave)
			m.Post("/accounts/{id}/test", user_setting.MailAccountTest)
			m.Post("/receive", user_setting.MailReceive)
			m.Get("/compose", user_setting.MailCompose)
			m.Get("/drafts", user_setting.MailDrafts)
			m.Post("/drafts", odm.ReqPerm("odm:mail:draft"), user_setting.MailSaveDraft)
			m.Post("/drafts/{id}/discard", odm.ReqPerm("odm:mail:draft"), user_setting.MailDiscardDraft)
			m.Get("/messages/{id}/ai/reply-draft", odm.ReqPerm("odm:mail:ai-reply"), user_setting.MailReplyAIHistory)
			m.Post("/messages/{id}/ai/reply-draft", odm.ReqPerm("odm:mail:ai-reply"), user_setting.MailPreviewAIReply)
			m.Post("/send", user_setting.MailSend)
			m.Get("/messages/{id}", user_setting.MailDetail)
			m.Post("/messages/{id}/read", user_setting.MailRead)
			m.Post("/messages/{id}/organize", odm.ReqPerm("odm:mail:organize"), user_setting.MailOrganize)
			m.Get("/messages/{id}/ai", odm.ReqPerm("odm:mail:ai-read"), user_setting.MailReaderAIHistory)
			m.Post("/messages/{id}/ai", odm.ReqPerm("odm:mail:ai-read"), user_setting.MailPreviewReaderAI)
			m.Post("/messages/{id}/contact-match", odm.ReqPerm("odm:mail:contact-match"), user_setting.MailConfirmContact)
			m.Post("/messages/{id}/leads", odm.ReqPerm("odm:mail:lead-link"), user_setting.MailLeadLink)
			m.Get("/messages/{id}/ai/recommend-leads", odm.ReqPerm("odm:mail:lead-link"), odm.ReqPerm("odm:mail:lead-recommend"), user_setting.MailLeadAIHistory)
			m.Post("/messages/{id}/ai/recommend-leads", odm.ReqPerm("odm:mail:lead-link"), odm.ReqPerm("odm:mail:lead-recommend"), user_setting.MailPreviewLeadSuggestions)
			m.Post("/messages/{id}/leads/{lead_id}/unlink", odm.ReqPerm("odm:mail:lead-link"), user_setting.MailLeadUnlink)
			m.Post("/messages/{id}/leads/{lead_id}/capture", odm.ReqPerm("odm:mail:lead-capture"), user_setting.MailCaptureLead)
			m.Get("/messages/{id}/leads/{lead_id}/ai/extract-demand", odm.ReqPerm("odm:mail:lead-capture"), odm.ReqPerm("odm:mail:demand-extract"), user_setting.MailDemandAIHistory)
			m.Post("/messages/{id}/leads/{lead_id}/ai/extract-demand", odm.ReqPerm("odm:mail:lead-capture"), odm.ReqPerm("odm:mail:demand-extract"), user_setting.MailPreviewDemand)
			m.Post("/messages/{id}/process-status", user_setting.MailConversionRetired)
			m.Get("/messages/{id}/to-requirement", user_setting.MailConversionRetired)
			m.Post("/messages/{id}/to-requirement", user_setting.MailConversionRetired)
			m.Get("/messages/{id}/to-followup", user_setting.MailConversionRetired)
			m.Post("/messages/{id}/to-followup", user_setting.MailConversionRetired)
			m.Get("/messages/{id}/html", user_setting.MailHTML)
			m.Get("/messages/{id}/attachments/{attachment_id}", user_setting.MailDownload)
		}, user_setting.MailMailboxGuard) // T33 ORG-05: another mailbox is read-only
		m.Get("", user_setting.Profile)
		m.Post("", user_setting.ProfilePost)
		m.Post("/update_preferences", user_setting.UpdatePreferences)
		m.Get("/change_password", auth.MustChangePassword)
		m.Post("/change_password", web.Bind[*forms.MustChangePasswordForm](), auth.MustChangePasswordPost)
		m.Post("/avatar", web.Bind[*forms.AvatarForm](), user_setting.AvatarPost)
		m.Post("/avatar/delete", user_setting.DeleteAvatar)
		m.Group("/account", func() {
			m.Combo("").Get(user_setting.Account).Post(web.Bind[*forms.ChangePasswordForm](), user_setting.AccountPost)
			m.Post("/email", web.Bind[*forms.AddEmailForm](), user_setting.EmailPost)
			m.Post("/email/delete", user_setting.DeleteEmail)
			m.Post("/delete", user_setting.DeleteAccount)
		})
		m.Group("/appearance", func() {
			m.Get("", user_setting.Appearance)
			m.Post("/language", web.Bind[*forms.UpdateLanguageForm](), user_setting.UpdateUserLang)
			m.Post("/hidden_comments", user_setting.UpdateUserHiddenComments)
			m.Post("/theme", web.Bind[*forms.UpdateThemeForm](), user_setting.UpdateUIThemePost)
		})
		m.Group("/notifications", func() {
			m.Get("", user_setting.Notifications)
			m.Post("/email", user_setting.NotificationsEmailPost)
			m.Post("/actions", user_setting.NotificationsActionsEmailPost)
		})
		m.Group("/security", func() {
			m.Get("", security.Security)
			m.Group("/two_factor", func() {
				m.Post("/regenerate_scratch", security.RegenerateScratchTwoFactor)
				m.Post("/disable", security.DisableTwoFactor)
				m.Get("/enroll", security.EnrollTwoFactor)
				m.Post("/enroll", web.Bind[*forms.TwoFactorAuthForm](), security.EnrollTwoFactorPost)
			})
			m.Group("/webauthn", func() {
				m.Post("/request_register", web.Bind[*forms.WebauthnRegistrationForm](), security.WebAuthnRegister)
				m.Post("/register", security.WebauthnRegisterPost)
				m.Post("/rename", security.WebauthnRename)
				m.Post("/delete", security.WebauthnDelete)
			})
			m.Post("/account_link", security.DeleteAccountLink)
		})

		m.Group("/applications", func() {
			// oauth2 applications
			m.Group("/oauth2", func() {
				m.Get("/{id}", user_setting.OAuth2ApplicationShow)
				m.Post("/{id}", web.Bind[*forms.EditOAuth2ApplicationForm](), user_setting.OAuthApplicationsEdit)
				m.Post("/{id}/regenerate_secret", user_setting.OAuthApplicationsRegenerateSecret)
				m.Post("", web.Bind[*forms.EditOAuth2ApplicationForm](), user_setting.OAuthApplicationsPost)
				m.Post("/{id}/delete", user_setting.DeleteOAuth2Application)
				m.Post("/{id}/revoke/{grantId}", user_setting.RevokeOAuth2Grant)
			}, oauth2Enabled)

			// access token applications
			m.Combo("").Get(user_setting.Applications).
				Post(user_setting.ApplicationsPost)
			m.Post("/delete", user_setting.DeleteApplication)
			m.Post("/regenerate", user_setting.ApplicationsRegenerateToken)
		})

		m.Combo("/keys").Get(user_setting.Keys).
			Post(web.Bind[*forms.AddKeyForm](), user_setting.KeysPost)
		m.Post("/keys/delete", user_setting.DeleteKey)
		m.Group("/packages", func() {
			m.Get("", user_setting.Packages)
			m.Group("/rules", func() {
				m.Group("/add", func() {
					m.Get("", user_setting.PackagesRuleAdd)
					m.Post("", web.Bind[*forms.PackageCleanupRuleForm](), user_setting.PackagesRuleAddPost)
				})
				m.Group("/{id}", func() {
					m.Get("", user_setting.PackagesRuleEdit)
					m.Post("", web.Bind[*forms.PackageCleanupRuleForm](), user_setting.PackagesRuleEditPost)
					m.Get("/preview", user_setting.PackagesRulePreview)
				})
			})
			m.Group("/cargo", func() {
				m.Post("/initialize", user_setting.InitializeCargoIndex)
				m.Post("/rebuild", user_setting.RebuildCargoIndex)
			})
			m.Post("/chef/regenerate_keypair", user_setting.RegenerateChefKeyPair)
		}, packagesEnabled)

		m.Group("/actions", func() {
			m.Get("", misc.LocationRedirect("./actions/general"))
			m.Group("/general", func() {
				m.Get("", shared_actions.GeneralSettings)
				m.Post("", shared_actions.UpdateGeneralSettings)
			})
			addSettingsRunnersRoutes()
			addSettingsSecretsRoutes()
			addSettingsVariablesRoutes()
			addSettingsScopedWorkflowsRoutes()
		}, actions.MustEnableActions)

		m.Get("/organization", user_setting.Organization)
		m.Get("/repos", user_setting.Repos)

		m.Group("/hooks", func() {
			m.Get("", user_setting.Webhooks)
			m.Post("/delete", user_setting.DeleteWebhook)
			addWebhookAddRoutes()
			m.Group("/{id}", func() {
				m.Get("", repo_setting.WebHooksEdit)
				m.Post("/replay/{uuid}", repo_setting.ReplayWebhook)
			})
			addWebhookEditRoutes()
		}, webhooksEnabled)

		m.Get("/audit_logs", user_setting.ViewAuditLogs)

		m.Group("/blocked_users", func() {
			m.Get("", user_setting.BlockedUsers)
			m.Post("", web.Bind[*forms.BlockUserForm](), user_setting.BlockedUsersPost)
		})
	}, reqSignIn, user_setting.SettingsCtxData)

	m.Group("/user", func() {
		m.Get("/activate", auth.Activate)
		m.Post("/activate", auth.ActivatePost)
		m.Any("/activate_email", auth.ActivateEmail)
		m.Get("/avatar/{username}/{size}", user.AvatarByUsernameSize)
		m.Get("/recover_account", auth.ResetPasswd)
		m.Post("/recover_account", auth.ResetPasswdPost)
		m.Get("/forgot_password", auth.ForgotPasswd)
		m.Post("/forgot_password", auth.ForgotPasswdPost)
		m.Get("/logout", auth.SignOut)
		m.Get("/stopwatches", reqSignIn, user.GetStopwatches)
		m.Get("/search_candidates", optExploreSignIn, user.SearchCandidates)
		m.Group("/oauth2", func() {
			m.Get("/{provider}", auth.SignInOAuth)
			m.Get("/{provider}/callback", auth.SignInOAuthCallback)
		})
	})
	// ***** END: User *****

	m.Get("/avatar/{hash}", user.AvatarByEmailHash)

	adminReq := verifyAuthWithOptionsWeb(&common.VerifyOptions{SignInRequired: true, AdminRequired: true})

	// ***** START: Admin *****

	// Organization user page (admin_users): lives in the admin area but is
	// authorized by the menu grant and button permissions, not adminReq.
	// Other /-/admin pages below stay behind adminReq.
	m.Group("/-/admin", func() {
		m.Get("/users", odm.OrgUsersPage)
		m.Get("/users/{id}/resign", odm.ReqPerm("odm:admin_users:resign"), odm.OffboardingPreview)
		m.Post("/users/{id}/resign", odm.ReqPerm("odm:admin_users:resign"), odm.OffboardingSubmit)
		m.Post("/users/pending/{id}/confirm-department", odm.ReqPerm("odm:admin_users:confirm-department"), odm.OrgPendingConfirmDepartment)
		m.Post("/users/departments/{id}/confirm-leader", odm.ReqPerm("odm:admin_users:confirm-department"), odm.OrgLeaderConfirm)
		// T33 ORG-04: organization share rules (menu admin_org_share).
		m.Get("/odm/org-shares", odm.OrgSharesPage)
		m.Post("/odm/org-shares", odm.ReqPerm("odm:admin_org_share:manage"), odm.OrgShareSave)
		m.Post("/odm/org-shares/{id}", odm.ReqPerm("odm:admin_org_share:manage"), odm.OrgShareSave)
		m.Post("/odm/org-shares/{id}/delete", odm.ReqPerm("odm:admin_org_share:manage"), odm.OrgShareDelete)
		m.Get("/odm/organization", odm.OrgUsersLegacyRedirect)
		m.Get("/odm/organization/dingtalk/settings", odm.OrgUsersDingTalkSettings)
		m.Group("/odm/organization/data", func() {
			org_routes.Register(m, func(handler func(*context.Base)) any {
				return func(ctx *context.Context) { handler(ctx.Base) }
			}, true)
		}, odm.OrgUsersDataGuard)
	}, reqSignIn)

	// ODM management
	m.Group("/-/admin/odm", func() {
		m.Get("/dingtalk", admin.ODMDingTalk)
		m.Post("/dingtalk/task-notifications", admin.ODMDingTalkTaskNoticeSettings)
		m.Post("/dingtalk/notices/{id}/retry", admin.ODMDingTalkNoticeRetry)
		m.Group("/dingtalk/data", func() {
			org_routes.RegisterDingTalk(m, func(handler func(*context.Base)) any {
				return func(ctx *context.Context) { handler(ctx.Base) }
			})
		})
		m.Get("/business-objects", odm.AdminBusinessObjectList)
		m.Get("/dictionaries", odm.AdminDictionaries)
		m.Post("/dictionaries", odm.AdminDictionarySave)
		m.Get("/dictionaries/{id}", odm.AdminDictionaries)
		m.Post("/dictionaries/{id}", odm.AdminDictionarySave)
		m.Post("/dictionaries/{id}/items", odm.AdminDictionaryItemSave)
		m.Post("/dictionaries/{id}/items/{item_id}", odm.AdminDictionaryItemSave)
		// Approval instances and flow configuration. Administrators may only
		// approve or return an instance, never reassign or delete it.
		m.Get("/approvals", odm.AdminApprovalInstanceList)
		// Flow configuration moved to /odm/approval-flows.
		m.Get("/approvals/flows", odm.AdminLegacyRedirect)
		m.Get("/approvals/flows/*", odm.AdminLegacyRedirect)
		m.Get("/approvals/{id}", odm.AdminApprovalDetail)
		m.Post("/approvals/{id}/decide", odm.AdminApprovalDecide)
		// T05 business event deliveries: list, dispatch due records, retry.
		m.Get("/business-events", odm.AdminBusinessEvents)
		m.Post("/business-events/dispatch", odm.AdminBusinessEventDispatch)
		m.Post("/business-events/deliveries/{id}/retry", odm.AdminBusinessEventRetry)
		m.Get("/data-rights", odm.AdminDataRightList)
		m.Post("/data-rights/{id}", odm.AdminDataRightSave)

		// Role and menu resource management
		m.Get("/roles", odm.AdminRoleList)
		m.Combo("/roles/default-menus").
			Get(odm.AdminRoleDefaultMenus).
			Post(odm.AdminRoleDefaultMenusApply)
		m.Combo("/roles/default-buttons").
			Get(odm.AdminRoleDefaultButtons).
			Post(odm.AdminRoleDefaultButtonsApply)
		m.Combo("/roles/new").
			Get(odm.AdminRoleNew).
			Post(odm.AdminRoleCreate)
		m.Combo("/roles/{id}/edit").
			Get(odm.AdminRoleEdit).
			Post(odm.AdminRoleUpdate)
		m.Post("/roles/{id}/status", odm.AdminRoleStatus)
		m.Post("/roles/{id}/delete", odm.AdminRoleDelete)
		m.Combo("/roles/{id}/menus").
			Get(odm.AdminRoleMenus).
			Post(odm.AdminRoleMenuSave)
		m.Get("/roles/{id}/members", odm.AdminRoleMembers)
		m.Post("/roles/{id}/members", odm.AdminRoleMemberAdd)
		m.Post("/roles/{id}/members/{user_id}/delete", odm.AdminRoleMemberRemove)
		m.Get("/user-roles", odm.AdminUserRoleList)
		m.Combo("/users/{user_id}/roles").
			Get(odm.AdminUserRoles).
			Post(odm.AdminUserRolesSave)
		m.Get("/menus", odm.AdminMenuResourceList)
		m.Post("/menus/{id}/status", odm.AdminMenuResourceStatus)
		m.Get("/ui-kit", odm.AdminUIKit)
		// Materials, customers, brands, suppliers and categories
		// moved to the front end; the old admin addresses answer with a
		// redirect to the new pages.
		m.Get("/materials", odm.AdminLegacyRedirect)
		m.Get("/materials/*", odm.AdminLegacyRedirect)
		m.Get("/customers", odm.AdminLegacyRedirect)
		m.Get("/customers/*", odm.AdminLegacyRedirect)
		m.Get("/brands", odm.AdminLegacyRedirect)
		m.Get("/brands/*", odm.AdminLegacyRedirect)

		m.Get("/suppliers", odm.AdminLegacyRedirect)
		m.Get("/suppliers/*", odm.AdminLegacyRedirect)
		m.Get("/categories", odm.AdminLegacyRedirect)
		m.Get("/categories/*", odm.AdminLegacyRedirect)
		// Business configuration pages moved to /odm/... (system group).
		for _, prefix := range []string{"/requirement-types", "/requirement-followup-types", "/task-types", "/schemas", "/process-templates", "/lead-stages", "/project-types", "/project-stages"} {
			m.Get(prefix, odm.AdminLegacyRedirect)
			m.Get(prefix+"/*", odm.AdminLegacyRedirect)
		}

	}, adminReq)

	m.Group("/-/admin", func() {
		m.Get("", admin.Dashboard)
		m.Get("/system_status", admin.SystemStatus)
		m.Post("", web.Bind[*forms.AdminDashboardForm](), admin.DashboardPost)

		m.Get("/self_check", admin.SelfCheck)
		m.Post("/self_check", admin.SelfCheckPost)

		m.Group("/config", func() {
			m.Get("", admin.Config)
			m.Post("", admin.ChangeConfig)
			m.Post("/test_mail", admin.SendTestMail)
			m.Post("/test_cache", admin.TestCache)
			m.Get("/settings", admin.ConfigSettings)
			m.Get("/automation-tasks", admin.AutomationTasks)
			m.Post("/automation-tasks", admin.SaveAutomationTask)
			m.Get("/ai", admin.AIServiceSettings)
			m.Post("/ai", admin.SaveAIServiceSettings)
			m.Post("/ai/assistant", admin.SaveAIAssistantSettings)
		})

		m.Group("/monitor", func() {
			m.Get("/ai_operations", admin.AIOperations)
			m.Get("/ai_operations/{id}", admin.AIOperationEdit)
			m.Post("/ai_operations/{id}", admin.AIOperationSave)
			m.Post("/ai_operations/{id}/toggle", admin.AIOperationToggle)
			m.Get("/ai_logs", admin.AILogs)
			m.Get("/ai_logs/{id}", admin.AILogDetail)
			m.Get("/audit_logs", admin.ViewAuditLogs)
			m.Get("/audit_logs/export", admin.ExportAuditLogs)
			m.Get("/stats", admin.MonitorStats)
			m.Get("/cron", admin.CronTasks)
			m.Get("/perftrace", admin.PerfTrace)
			m.Get("/stacktrace", admin.Stacktrace)
			m.Post("/stacktrace/cancel/{pid}", admin.StacktraceCancel)
			m.Get("/queue", admin.Queues)
			m.Group("/queue/{qid}", func() {
				m.Get("", admin.QueueManage)
				m.Post("/set", admin.QueueSet)
				m.Post("/remove-all-items", admin.QueueRemoveAllItems)
			})
			m.Get("/diagnosis", admin.MonitorDiagnosis)
		})

		m.Group("/users", func() {
			m.Get("/dingtalk-provision", admin.ODMDingTalkProvision)
			m.Post("/dingtalk-provision/rule", admin.ODMDingTalkProvisionSaveRule)
			m.Post("/dingtalk-provision/preview", admin.ODMDingTalkProvisionPreview)
			m.Post("/dingtalk-provision/execute", admin.ODMDingTalkProvisionExecute)
			m.Combo("/new").Get(admin.NewUser).Post(web.Bind[*forms.AdminCreateUserForm](), admin.NewUserPost)
			m.Get("/{userid}", admin.ViewUser)
			m.Combo("/{userid}/edit").Get(admin.EditUser).Post(web.Bind[*forms.AdminEditUserForm](), admin.EditUserPost)
			m.Post("/{userid}/impersonate", admin.ImpersonateUser)
			m.Post("/{userid}/delete", admin.DeleteUser)
			m.Post("/{userid}/avatar", web.Bind[*forms.AvatarForm](), admin.AvatarPost)
			m.Post("/{userid}/avatar/delete", admin.DeleteAvatar)
			m.Post("/{userid}/access_tokens", admin.NewBotTokenPost)
			m.Post("/{userid}/access_tokens/delete", admin.DeleteBotToken)
			m.Post("/{userid}/access_tokens/regenerate", admin.RegenerateBotToken)
			m.Post("/{userid}/orgs/{org_id}/remove", admin.RemoveUserFromOrg)
			m.Post("/{userid}/orgs/remove-all", admin.RemoveUserFromAllOrgs)
		})

		m.Group("/badges", func() {
			m.Get("", admin.Badges)
			m.Combo("/new").Get(admin.NewBadge).Post(web.Bind[*forms.AdminCreateBadgeForm](), admin.NewBadgePost)
			m.Get("/slug/{badge_slug}", admin.ViewBadge)
			m.Combo("/slug/{badge_slug}/edit").Get(admin.EditBadge).Post(web.Bind[*forms.AdminEditBadgeForm](), admin.EditBadgePost)
			m.Post("/slug/{badge_slug}/delete", admin.DeleteBadge)
			m.Combo("/slug/{badge_slug}/users").Get(admin.BadgeUsers).Post(admin.BadgeUsersPost)
			m.Post("/slug/{badge_slug}/users/delete", admin.DeleteBadgeUser)
		})

		m.Group("/emails", func() {
			m.Get("", admin.Emails)
			m.Post("/activate", admin.ActivateEmail)
			m.Post("/delete", admin.DeleteEmail)
		})

		m.Group("/orgs", func() {
			m.Get("", admin.Organizations)
		})

		m.Group("/repos", func() {
			m.Get("", admin.Repos)
			m.Post("/delete", admin.DeleteRepo)
		})

		m.Group("/packages", func() {
			m.Get("", admin.Packages)
			m.Post("/delete", admin.DeletePackageVersion)
			m.Post("/cleanup", admin.CleanupExpiredData)
		}, packagesEnabled)

		m.Group("/hooks", func() {
			m.Get("", admin.DefaultOrSystemWebhooks)
			m.Post("/delete", admin.DeleteDefaultOrSystemWebhook)
			m.Group("/{id}", func() {
				m.Get("", repo_setting.WebHooksEdit)
				m.Post("/replay/{uuid}", repo_setting.ReplayWebhook)
			})
			addWebhookEditRoutes()
		}, webhooksEnabled)

		m.Group("/{configType:default-hooks|system-hooks}", func() {
			addWebhookAddRoutes()
		})

		m.Group("/auths", func() {
			m.Get("", admin.Authentications)
			m.Combo("/new").Get(admin.NewAuthSource).Post(web.Bind[*forms.AuthenticationForm](), admin.NewAuthSourcePost)
			m.Combo("/{authid}").Get(admin.EditAuthSource).
				Post(web.Bind[*forms.AuthenticationForm](), admin.EditAuthSourcePost)
			m.Post("/{authid}/delete", admin.DeleteAuthSource)
		})

		m.Group("/notices", func() {
			m.Get("", admin.Notices)
			m.Post("/delete", admin.DeleteNotices)
			m.Post("/empty", admin.EmptyNotices)
		})

		m.Group("/applications", func() {
			m.Get("", admin.Applications)
			m.Post("/oauth2", web.Bind[*forms.EditOAuth2ApplicationForm](), admin.ApplicationsPost)
			m.Group("/oauth2/{id}", func() {
				m.Combo("").Get(admin.EditApplication).Post(web.Bind[*forms.EditOAuth2ApplicationForm](), admin.EditApplicationPost)
				m.Post("/regenerate_secret", admin.ApplicationsRegenerateSecret)
				m.Post("/delete", admin.DeleteApplication)
			})
		}, oauth2Enabled)

		m.Group("/actions", func() {
			m.Get("", misc.LocationRedirect("./actions/runners"))
			addSettingsRunnersRoutes()
			m.Post("/runners/bulk", shared_actions.RunnerBulkActionPost)
			addSettingsVariablesRoutes()
			addSettingsScopedWorkflowsRoutes()
			m.Get("/job_queue", shared_actions.JobQueue)
		})
	}, adminReq, ctxDataSet(reqctx.ContextData{"EnableOAuth2": setting.OAuth2.Enabled, "EnablePackages": setting.Packages.Enabled}))

	// ***** END: Admin *****

	m.Methods("GET, OPTIONS", "/attachments/{uuid}", optionsCorsHandler(), webAuth.AllowBasic, webAuth.AllowOAuth2, optSignIn, repo.GetAttachment)

	m.Group("", func() {
		// "UsernamePreRoute" is used to rewrite username with a suffix like "/username.png" to "/-/ownername.png/username"
		m.Get("/-/ownername.png/{username}", user.AvatarByUsernameSize)
		m.Get("/-/ownername.keys/{username}", user.ShowSSHKeys)
		m.Get("/-/ownername.gpg/{username}", user.ShowGPGKeys)
		// tokens only authenticate feeds, the other variants render data outside any token scope
		m.Get("/-/ownername.rss/{username}", webAuth.AllowBasic, feed.ShowUserFeedRSS)
		m.Get("/-/ownername.atom/{username}", webAuth.AllowBasic, feed.ShowUserFeedAtom)
		m.Get("/{username}", user.OwnerProfile)
	}, optSignIn, context.UserAssignmentWeb(), context.ReqContextUserVisibleToDoer())

	m.Post("/{username}", reqSignIn, context.UserAssignmentWeb(), context.ReqContextUserVisibleToDoer(), user.ActionUserFollow)

	reqRepoAdmin := context.RequireRepoAdmin()
	reqRepoCodeWriter := context.RequireUnitWriter(unit.TypeCode)
	reqRepoReleaseWriter := context.RequireUnitWriter(unit.TypeReleases)
	reqRepoReleaseReader := context.RequireUnitReader(unit.TypeReleases)
	reqRepoProjectsReader := context.RequireUnitReader(unit.TypeProjects)
	reqRepoProjectsWriter := context.RequireUnitWriter(unit.TypeProjects)
	reqRepoActionsReader := context.RequireUnitReader(unit.TypeActions)
	reqRepoActionsWriter := context.RequireUnitWriter(unit.TypeActions)

	// the legacy names "reqRepoXxx" should be renamed to the correct name "reqUnitXxx", these permissions are for units, not repos
	reqUnitsWithMarkdown := context.RequireUnitReader(unit.TypeCode, unit.TypeIssues, unit.TypePullRequests, unit.TypeReleases, unit.TypeWiki)
	reqUnitsWithMentions := context.RequireUnitReader(unit.TypeIssues, unit.TypePullRequests, unit.TypeReleases, unit.TypeWiki, unit.TypeProjects)
	reqUnitCodeReader := context.RequireUnitReader(unit.TypeCode)
	reqUnitIssuesReader := context.RequireUnitReader(unit.TypeIssues)
	reqUnitPullsReader := context.RequireUnitReader(unit.TypePullRequests)
	reqUnitWikiReader := context.RequireUnitReader(unit.TypeWiki)
	reqUnitWikiWriter := context.RequireUnitWriter(unit.TypeWiki)

	reqPackageAccess := func(accessMode perm.AccessMode) func(ctx *context.Context) {
		return func(ctx *context.Context) {
			if ctx.Package.AccessMode < accessMode {
				ctx.NotFound()
			}
		}
	}

	individualPermsChecker := func(ctx *context.Context) {
		// org permissions have been checked in context.OrgAssignment(), but individual permissions haven't been checked.
		if ctx.ContextUser.IsIndividual() {
			switch ctx.ContextUser.Visibility {
			case structs.VisibleTypePrivate:
				if ctx.Doer == nil || (ctx.ContextUser.ID != ctx.Doer.ID && !ctx.Doer.IsAdmin) {
					ctx.NotFound()
					return
				}
			case structs.VisibleTypeLimited:
				if ctx.Doer == nil {
					ctx.NotFound()
					return
				}
			}
		}
	}

	m.Group("/org", func() {
		m.Group("/{org}", func() {
			m.Get("/members", org.Members)
		}, context.OrgAssignment(context.OrgAssignmentOptions{}))
	}, optSignIn)
	// end "/org": members

	m.Group("/org", func() {
		m.Group("", func() {
			m.Get("/create", org.Create)
			m.Post("/create", web.Bind[*forms.CreateOrgForm](), org.CreatePost)
		})

		m.Group("/invite/{token}", func() {
			m.Get("", org.TeamInvite)
			m.Post("", org.TeamInvitePost)
		})

		m.Group("/{org}", func() {
			m.Get("/dashboard", user.Dashboard)
			m.Get("/dashboard/{team}", user.Dashboard)
			m.Get("/dashboard/-/heatmap", context.ReqContextUserVisibleToDoer(), user.DashboardHeatmap)
			m.Get("/dashboard/-/heatmap/{team}", context.ReqContextUserVisibleToDoer(), user.DashboardHeatmap)
			m.Get("/issues", user.Issues)
			m.Get("/issues/{team}", user.Issues)
			m.Get("/pulls", user.Pulls)
			m.Get("/pulls/{team}", user.Pulls)
			m.Get("/milestones", reqMilestonesDashboardPageEnabled, user.Milestones)
			m.Get("/milestones/{team}", reqMilestonesDashboardPageEnabled, user.Milestones)
			m.Post("/members/action/{action}", org.MembersAction)
			m.Get("/teams", org.Teams)
		}, context.OrgAssignment(context.OrgAssignmentOptions{RequireMember: true, RequireTeamMember: true}))

		m.Group("/{org}", func() {
			m.Get("/teams/{team}", org.TeamMembers)
			m.Get("/teams/{team}/repositories", org.TeamRepositories)
			m.Post("/teams/{team}/action/{action}", org.TeamsAction)
			m.Post("/teams/{team}/action/repo/{action}", org.TeamsRepoAction)
		}, context.OrgAssignment(context.OrgAssignmentOptions{RequireMember: true, RequireTeamMember: true}))

		m.Group("/{org}", func() {
			m.Get("/teams/-/search", org.SearchTeam)
		}, context.OrgAssignment(context.OrgAssignmentOptions{RequireMember: true}))

		// require owner permission
		m.Group("/{org}", func() {
			m.Get("/teams/new", org.NewTeam)
			m.Post("/teams/new", web.Bind[*forms.CreateTeamForm](), org.NewTeamPost)
			m.Get("/teams/{team}/edit", org.EditTeam)
			m.Post("/teams/{team}/edit", web.Bind[*forms.CreateTeamForm](), org.EditTeamPost)
			m.Post("/teams/{team}/delete", org.DeleteTeam)

			m.Get("/worktime", context.OrgAssignment(context.OrgAssignmentOptions{RequireOwner: true}), org.Worktime)

			m.Group("/settings", func() {
				m.Combo("").Get(org.Settings).
					Post(web.Bind[*forms.UpdateOrgSettingForm](), org.SettingsPost)
				m.Post("/avatar", web.Bind[*forms.AvatarForm](), org.SettingsAvatar)
				m.Post("/avatar/delete", org.SettingsDeleteAvatar)
				m.Group("/applications", func() {
					m.Get("", org.Applications)
					m.Post("/oauth2", web.Bind[*forms.EditOAuth2ApplicationForm](), org.OAuthApplicationsPost)
					m.Group("/oauth2/{id}", func() {
						m.Combo("").Get(org.OAuth2ApplicationShow).Post(web.Bind[*forms.EditOAuth2ApplicationForm](), org.OAuth2ApplicationEdit)
						m.Post("/regenerate_secret", org.OAuthApplicationsRegenerateSecret)
						m.Post("/delete", org.DeleteOAuth2Application)
					})
				}, oauth2Enabled)

				m.Group("/hooks", func() {
					m.Get("", org.Webhooks)
					m.Post("/delete", org.DeleteWebhook)
					addWebhookAddRoutes()
					m.Group("/{id}", func() {
						m.Get("", repo_setting.WebHooksEdit)
						m.Post("/replay/{uuid}", repo_setting.ReplayWebhook)
					})
					addWebhookEditRoutes()
				}, webhooksEnabled)

				m.Group("/labels", func() {
					m.Get("", org.RetrieveLabels, org.Labels)
					m.Post("/new", web.Bind[*forms.CreateLabelForm](), org.NewLabel)
					m.Post("/edit", web.Bind[*forms.CreateLabelForm](), org.UpdateLabel)
					m.Post("/delete", org.DeleteLabel)
					m.Post("/initialize", web.Bind[*forms.InitializeLabelsForm](), org.InitializeLabels)
				})

				m.Group("/actions", func() {
					m.Get("", misc.LocationRedirect("./actions/general"))
					m.Group("/general", func() {
						m.Get("", shared_actions.GeneralSettings)
						m.Post("", shared_actions.UpdateGeneralSettings)
					})
					addSettingsRunnersRoutes()
					addSettingsSecretsRoutes()
					addSettingsVariablesRoutes()
					addSettingsScopedWorkflowsRoutes()
				}, actions.MustEnableActions)

				m.Get("/audit_logs", org_setting.ViewAuditLogs)

				m.Post("/rename", web.Bind[*forms.RenameOrgForm](), org.SettingsRenamePost)
				m.Post("/delete", org.SettingsDeleteOrgPost)
				m.Post("/visibility", org.SettingsChangeVisibilityPost)

				m.Group("/packages", func() {
					m.Get("", org.Packages)
					m.Group("/rules", func() {
						m.Group("/add", func() {
							m.Get("", org.PackagesRuleAdd)
							m.Post("", web.Bind[*forms.PackageCleanupRuleForm](), org.PackagesRuleAddPost)
						})
						m.Group("/{id}", func() {
							m.Get("", org.PackagesRuleEdit)
							m.Post("", web.Bind[*forms.PackageCleanupRuleForm](), org.PackagesRuleEditPost)
							m.Get("/preview", org.PackagesRulePreview)
						})
					})
					m.Group("/cargo", func() {
						m.Post("/initialize", org.InitializeCargoIndex)
						m.Post("/rebuild", org.RebuildCargoIndex)
					})
				}, packagesEnabled)

				m.Group("/blocked_users", func() {
					m.Get("", org.BlockedUsers)
					m.Post("", web.Bind[*forms.BlockUserForm](), org.BlockedUsersPost)
				})
			}, ctxDataSet(reqctx.ContextData{"EnableOAuth2": setting.OAuth2.Enabled, "EnablePackages": setting.Packages.Enabled, "PageIsOrgSettings": true}))
		}, context.OrgAssignment(context.OrgAssignmentOptions{RequireOwner: true}))
	}, reqSignIn)
	// end "/org": most org routes

	m.Group("/repo", func() {
		m.Get("/create", repo.Create)
		m.Post("/create", web.Bind[*forms.CreateRepoForm](), repo.CreatePost)
		m.Get("/migrate", repo.Migrate)
		m.Post("/migrate", repo.MigratePost)
		m.Get("/search", repo.SearchRepo)
	}, reqSignIn)
	// end "/repo": create, migrate, search

	m.Group("/{username}/-", func() {
		if setting.Packages.Enabled {
			m.Group("/packages", func() {
				m.Get("", user.ListPackages)
				m.Group("/{type}/{name}", func() {
					m.Get("", user.RedirectToLastVersion)
					m.Get("/versions", user.ListPackageVersions)
					m.Group("/{version}", func() {
						m.Get("", user.ViewPackageVersion)
						m.Post("", reqPackageAccess(perm.AccessModeWrite), user.PackageVersionDelete)
						m.Get("/{version_sub}", user.ViewPackageVersion)
						m.Get("/modules/{submodule}", user.ViewPackageVersion)
						m.Group("/terraform", func() {
							m.Post("/lock", user.ActionPackageTerraformLock)
							m.Post("/unlock", user.ActionPackageTerraformUnlock)
						}, reqPackageAccess(perm.AccessModeWrite))
						m.Get("/files/{fileid}", user.DownloadPackageFile)
					})
				})
				m.Group("/settings/{type}/{name}", func() {
					m.Get("", user.PackageSettings)
					m.Post("", web.Bind[*forms.PackageSettingForm](), user.PackageSettingsPost)
				}, reqPackageAccess(perm.AccessModeWrite))
			}, context.PackageAssignment(), reqPackageAccess(perm.AccessModeRead))
		}

		// at the moment, only editing "owner-level projects" need to "mention", maybe in the future we can relax the permission check
		m.Get("/mentions-in-owner", reqAnyRepoUnitAccess(unit.TypeProjects, perm.AccessModeWrite, true), org.GetMentionsInOwner)

		m.Get("/repositories", org.Repositories)
		m.Get("/heatmap", context.ReqContextUserVisibleToDoer(), user.DashboardHeatmap)

		m.Group("/projects", func() {
			m.Group("", func() {
				m.Get("", org.Projects)
				m.Get("/{id}", org.ViewProject)
				m.Get("/{id}/workflows", org.ProjectWorkflows)
				m.Get("/{id}/workflows/{workflow_id}", org.ProjectWorkflows)
			}, reqAnyRepoUnitAccess(unit.TypeProjects, perm.AccessModeRead, true))
			m.Group("", func() {
				m.Get("/new", org.RenderNewProject)
				m.Post("/new", web.Bind[*forms.CreateProjectForm](), org.NewProjectPost)
				m.Group("/{id}", func() {
					m.Post("/delete", org.DeleteProject)

					m.Get("/edit", org.RenderEditProject)
					m.Post("/edit", web.Bind[*forms.CreateProjectForm](), org.EditProjectPost)
					m.Post("/{action:open|close}", org.ChangeProjectStatus)

					addProjectBoardRoutes(m)
					addProjectWorkflowRoutes(m)
				})
			}, reqSignIn, reqAnyRepoUnitAccess(unit.TypeProjects, perm.AccessModeWrite, true), func(ctx *context.Context) {
				if ctx.ContextUser.IsIndividual() && ctx.ContextUser.ID != ctx.Doer.ID {
					ctx.NotFound()
					return
				}
			})
		}, reqAnyRepoUnitAccess(unit.TypeProjects, perm.AccessModeRead, true), individualPermsChecker)

		m.Group("", func() {
			m.Get("/code", user.CodeSearch)
		}, reqAnyRepoUnitAccess(unit.TypeCode, perm.AccessModeRead, false), individualPermsChecker)
	}, optSignIn, context.UserAssignmentWeb(), context.OrgAssignment(context.OrgAssignmentOptions{}))
	// end "/{username}/-": packages, projects, code

	m.Group("/{username}/{reponame}/-", func() {
		m.Group("/migrate", func() {
			m.Get("/status", repo.MigrateStatus)
		})
	}, optSignIn, context.RepoAssignment, reqUnitCodeReader)
	// end "/{username}/{reponame}/-": migrate

	m.Group("/{username}/{reponame}/-", func() {
		m.Get("/mentions-in-repo", repo.GetMentionsInRepo)
	}, optSignIn, context.RepoAssignment, reqUnitsWithMentions)
	// end "/{username}/{reponame}/-": mentions

	m.Group("/{username}/{reponame}/settings", func() {
		m.Group("", func() {
			m.Combo("").Get(repo_setting.Settings).
				Post(web.Bind[*forms.RepoSettingForm](), repo_setting.SettingsPost)
		}, repo_setting.SettingsCtxData)
		m.Post("/avatar", web.Bind[*forms.AvatarForm](), repo_setting.SettingsAvatar)
		m.Post("/avatar/delete", repo_setting.SettingsDeleteAvatar)

		m.Combo("/public_access").Get(repo_setting.PublicAccess).Post(repo_setting.PublicAccessPost)

		m.Group("/collaboration", func() {
			m.Combo("").Get(repo_setting.Collaboration).Post(repo_setting.CollaborationPost)
			m.Post("/access_mode", repo_setting.ChangeCollaborationAccessMode)
			m.Post("/delete", repo_setting.DeleteCollaboration)
			m.Group("/team", func() {
				m.Post("", repo_setting.AddTeamPost)
				m.Post("/delete", repo_setting.DeleteTeam)
			})
		})

		m.Group("/branches", func() {
			m.Post("/", repo_setting.SetDefaultBranchPost)
		}, repo.MustBeNotEmpty)

		m.Group("/branches", func() {
			m.Get("/", repo_setting.ProtectedBranchRules)
			m.Combo("/edit").Get(repo_setting.SettingsProtectedBranch).
				Post(context.RepoMustNotBeArchived(), repo_setting.SettingsProtectedBranchPost)
			m.Post("/{id}/delete", repo_setting.DeleteProtectedBranchRulePost)
			m.Post("/priority", context.RepoMustNotBeArchived(), repo_setting.UpdateBranchProtectionPriories)
		})

		m.Group("/tags", func() {
			m.Get("", repo_setting.ProtectedTags)
			m.Post("", web.Bind[*forms.ProtectTagForm](), context.RepoMustNotBeArchived(), repo_setting.NewProtectedTagPost)
			m.Post("/delete", context.RepoMustNotBeArchived(), repo_setting.DeleteProtectedTagPost)
			m.Get("/{id}", repo_setting.EditProtectedTag)
			m.Post("/{id}", web.Bind[*forms.ProtectTagForm](), context.RepoMustNotBeArchived(), repo_setting.EditProtectedTagPost)
		})

		m.Group("/hooks/git", func() {
			m.Get("", repo_setting.GitHooks)
			m.Combo("/{name}").Get(repo_setting.GitHooksEdit).
				Post(repo_setting.GitHooksEditPost)
		}, context.GitHookService())

		m.Group("/hooks", func() {
			m.Get("", repo_setting.Webhooks)
			m.Post("/delete", repo_setting.DeleteWebhook)
			addWebhookAddRoutes()
			m.Group("/{id}", func() {
				m.Get("", repo_setting.WebHooksEdit)
				m.Post("/test", repo_setting.TestWebhook)
				m.Post("/replay/{uuid}", repo_setting.ReplayWebhook)
			})
			addWebhookEditRoutes()
		}, webhooksEnabled)

		m.Group("/keys", func() {
			m.Combo("").Get(repo_setting.DeployKeys).
				Post(repo_setting.DeployKeysPost)
			m.Post("/generate-token", repo_setting.DeployKeyGenerateToken)
			m.Post("/regenerate-token", repo_setting.DeployKeyRegenerateToken)
			m.Post("/delete", repo_setting.DeleteDeployKey)
		})

		m.Group("/lfs", func() {
			m.Get("/", repo_setting.LFSFiles)
			m.Get("/show/{oid}", repo_setting.LFSFileGet)
			m.Post("/delete/{oid}", repo_setting.LFSDelete)
			m.Get("/pointers", repo_setting.LFSPointerFiles)
			m.Post("/pointers/associate", repo_setting.LFSAutoAssociate)
			m.Get("/find", repo_setting.LFSFileFind)
			m.Group("/locks", func() {
				m.Get("/", repo_setting.LFSLocks)
				m.Post("/", repo_setting.LFSLockFile)
				m.Post("/{lid}/unlock", repo_setting.LFSUnlock)
			})
		})
		m.Group("/actions/general", func() {
			m.Get("", repo_setting.ActionsGeneralSettings)
			m.Post("/actions_unit", repo_setting.ActionsUnitPost)
		}) // doesn't require actions enabled
		m.Group("/actions", func() {
			m.Get("", misc.LocationRedirect("./actions/general"))
			addSettingsRunnersRoutes()
			addSettingsSecretsRoutes()
			addSettingsVariablesRoutes()
			m.Group("/general", func() {
				m.Group("/collaborative_owner", func() {
					m.Post("/add", repo_setting.AddCollaborativeOwner)
					m.Post("/delete", repo_setting.DeleteCollaborativeOwner)
				})
				m.Post("/token_permissions", repo_setting.UpdateTokenPermissions)
			})
		}, actions.MustEnableActions)
		m.Get("/audit_logs", repo_setting.ViewAuditLogs)
		// the follow handler must be under "settings", otherwise this incomplete repo can't be accessed
		m.Group("/migrate", func() {
			m.Post("/retry", repo.MigrateRetryPost)
			m.Post("/cancel", repo.MigrateCancelPost)
		})
	},
		reqSignIn, context.RepoAssignment, reqRepoAdmin,
		ctxDataSet(reqctx.ContextData{"PageIsRepoSettings": true, "LFSStartServer": setting.LFS.StartServer}),
	)
	// end "/{username}/{reponame}/settings"

	// user/org home, including rss feeds like "/{username}/{reponame}.rss"
	m.Get("/{username}/{reponame}", optSignIn, webAuth.AllowBasic, context.RepoAssignment, context.RepoRefByType(git.RefTypeBranch), repo.Home)

	m.Post("/{username}/{reponame}/markup", optSignIn, context.RepoAssignment, reqUnitsWithMarkdown, web.Bind[*structs.MarkupOption](), misc.Markup)

	m.Group("/{username}/{reponame}", func() {
		m.Group("/tree-list", func() {
			m.Get("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.TreeList)
			m.Get("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.TreeList)
			m.Get("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.TreeList)
		})
		m.Group("/tree-view", func() {
			m.Get("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.TreeViewNodes)
			m.Get("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.TreeViewNodes)
			m.Get("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.TreeViewNodes)
		})
		m.Get("/compare", repo.MustBeNotEmpty, repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.SetWhitespaceBehavior, repo.CompareDiff)
		m.Get("/compare/*", repo.MustBeNotEmpty, repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.SetWhitespaceBehavior, repo.CompareDiff)
		m.Post("/compare/*", repo.MustBeNotEmpty, repo.SetEditorconfigIfExists, reqSignIn, context.RepoMustNotBeArchived(), reqUnitPullsReader, repo.MustAllowPulls, web.Bind[*forms.CreateIssueForm](), repo.SetWhitespaceBehavior, repo.CompareAndPullRequestPost)
		m.Get("/pulls/new/*", repo.PullsNewRedirect)
	}, optSignIn, context.RepoAssignment, reqUnitCodeReader)
	// end "/{username}/{reponame}": repo code: find, compare, list

	addIssuesPullsViewRoutes := func() {
		// for /{username}/{reponame}/issues" or "/{username}/{reponame}/pulls"
		m.Get("/posters", repo.IssuePullPosters)
		m.Group("/{index}", func() {
			m.Get("/info", repo.GetIssueInfo)
			m.Get("/attachments", repo.GetIssueAttachments)
			m.Get("/attachments/{uuid}", repo.GetAttachment)
			m.Group("/content-history", func() {
				m.Get("/overview", repo.GetContentHistoryOverview)
				m.Get("/list", repo.GetContentHistoryList)
				m.Get("/detail", repo.GetContentHistoryDetail)
			})
		})
	}
	// FIXME: many "pulls" requests are sent to "issues" endpoints correctly, so the issue endpoints have to tolerate pull request permissions at the moment
	m.Group("/{username}/{reponame}/{type:issues}", addIssuesPullsViewRoutes, optSignIn, context.RepoAssignment, context.RequireUnitReader(unit.TypeIssues, unit.TypePullRequests))
	m.Group("/{username}/{reponame}/{type:pulls}", addIssuesPullsViewRoutes, optSignIn, context.RepoAssignment, reqUnitPullsReader)

	m.Group("/{username}/{reponame}", func() {
		m.Get("/comments/{id}/attachments", repo.GetCommentAttachments)
		m.Get("/labels", repo.RetrieveLabelsForList, repo.Labels)
		m.Get("/milestones", repo.Milestones)
		m.Get("/milestone/{id}", repo.MilestoneIssuesAndPulls)
		m.Get("/issues/suggestions", repo.IssueSuggestions)
	}, optSignIn, context.RepoAssignment, context.RequireUnitReader(unit.TypeIssues, unit.TypePullRequests)) // issue/pull attachments, labels, milestones
	// end "/{username}/{reponame}": view milestone, label, issue, pull, etc

	m.Group("/{username}/{reponame}/{type:issues}", func() {
		// these handlers also check unit permissions internally
		m.Get("", repo.Issues)
		m.Get("/{index}", repo.ViewIssue) // also do pull-request redirection (".../issues/{PR-number}" -> ".../pulls/{PR-number}")
	}, optSignIn, context.RepoAssignment, context.RequireUnitReader(unit.TypeIssues, unit.TypePullRequests, unit.TypeExternalTracker))
	// end "/{username}/{reponame}": issue list, issue view (pull-request redirection), external tracker

	m.Group("/{username}/{reponame}", func() { // edit issues, pulls, labels, milestones, etc
		m.Group("/issues", func() {
			m.Group("/new", func() {
				m.Combo("").Get(repo.NewIssue).
					Post(web.Bind[*forms.CreateIssueForm](), repo.NewIssuePost)
				m.Get("/choose", repo.NewIssueChooseTemplate)
			})
			m.Get("/search", repo.SearchRepoIssuesJSON)
		}, reqUnitIssuesReader)

		addIssuesPullsUpdateRoutes := func() {
			// for "/{username}/{reponame}/issues" or "/{username}/{reponame}/pulls"
			m.Group("/{index}", func() {
				m.Post("/title", repo.UpdateIssueTitle)
				m.Post("/content", repo.UpdateIssueContent)
				m.Post("/deadline", repo.UpdateIssueDeadline)
				m.Post("/watch", repo.IssueWatch)
				m.Post("/ref", repo.UpdateIssueRef)
				m.Post("/pin", reqRepoAdmin, repo.IssuePinOrUnpin)
				m.Post("/viewed-files", repo.UpdateViewedFiles)
				m.Group("/dependency", func() {
					m.Post("/add", repo.AddDependency)
					m.Post("/delete", repo.RemoveDependency)
				})
				m.Combo("/comments").Post(web.Bind[*forms.CreateCommentForm](), repo.NewComment)
				m.Group("/times", func() {
					m.Post("/add", web.Bind[*forms.AddTimeManuallyForm](), repo.AddTimeManually)
					m.Post("/{timeid}/delete", repo.DeleteTime)
					m.Group("/stopwatch", func() {
						m.Post("/start", repo.IssueStartStopwatch)
						m.Post("/stop", repo.IssueStopStopwatch)
						m.Post("/cancel", repo.CancelStopwatch)
					})
				})
				m.Post("/time_estimate", repo.UpdateIssueTimeEstimate)
				m.Post("/reactions/{action}", web.Bind[*forms.ReactionForm](), repo.ChangeIssueReaction)
				m.Post("/lock", web.Bind[*forms.IssueLockForm](), repo.LockIssue)
				m.Post("/unlock", repo.UnlockIssue)
				m.Post("/delete", reqRepoAdmin, repo.DeleteIssue)
				m.Post("/content-history/soft-delete", repo.SoftDeleteContentHistory)
			})

			m.Post("/attachments", repo.UploadIssueAttachment)
			m.Post("/attachments/remove", repo.DeletePendingAttachment)

			m.Post("/labels", repo.UpdateIssueLabel)
			m.Post("/milestone", repo.UpdateIssueMilestone)
			m.Post("/projects", reqRepoProjectsReader, repo.UpdateIssueProject)
			m.Post("/projects/column", reqRepoProjectsWriter, repo.UpdateIssueProjectColumn)
			m.Post("/assignee", repo.UpdateIssueAssignee)
			m.Post("/status", repo.UpdateIssueStatus)
			m.Post("/delete", reqRepoAdmin, repo.BatchDeleteIssues)
			m.Delete("/unpin/{index}", reqRepoAdmin, repo.IssueUnpin)
			m.Post("/move_pin", reqRepoAdmin, repo.IssuePinMove)
		}
		// FIXME: many "pulls" requests are sent to "issues" endpoints incorrectly, so the issue endpoints have to tolerate pull request permissions at the moment
		m.Group("/{type:issues}", addIssuesPullsUpdateRoutes, context.RequireUnitReader(unit.TypeIssues, unit.TypePullRequests), context.RepoMustNotBeArchived())
		m.Group("/{type:pulls}", addIssuesPullsUpdateRoutes, reqUnitPullsReader, context.RepoMustNotBeArchived())

		m.Group("/comments/{id}", func() {
			m.Post("", repo.UpdateCommentContent)
			m.Post("/delete", repo.DeleteComment)
			m.Post("/reactions/{action}", web.Bind[*forms.ReactionForm](), repo.ChangeCommentReaction)
		}) // edit issue/pull comment

		m.Group("/labels", func() {
			m.Post("/new", web.Bind[*forms.CreateLabelForm](), repo.NewLabel)
			m.Post("/edit", web.Bind[*forms.CreateLabelForm](), repo.UpdateLabel)
			m.Post("/delete", repo.DeleteLabel)
			m.Post("/initialize", web.Bind[*forms.InitializeLabelsForm](), repo.InitializeLabels)
		}, context.RequireUnitWriter(unit.TypeIssues, unit.TypePullRequests))

		m.Group("/milestones", func() {
			m.Combo("/new").Get(repo.NewMilestone).
				Post(web.Bind[*forms.CreateMilestoneForm](), repo.NewMilestonePost)
			m.Get("/{id}/edit", repo.EditMilestone)
			m.Post("/{id}/edit", web.Bind[*forms.CreateMilestoneForm](), repo.EditMilestonePost)
			m.Post("/{id}/{action}", repo.ChangeMilestoneStatus)
			m.Post("/delete", repo.DeleteMilestone)
		}, context.RequireUnitWriter(unit.TypeIssues, unit.TypePullRequests))

		// FIXME: many "pulls" requests are sent to "issues" endpoints incorrectly, need to move these routes to the proper place
		m.Group("/issues", func() {
			m.Post("/request_review", repo.UpdatePullReviewRequest)
			m.Post("/dismiss_review", reqRepoAdmin, web.Bind[*forms.DismissReviewForm](), repo.DismissReview)
			m.Post("/resolve_conversation", repo.SetShowOutdatedComments, repo.UpdateResolveConversation)
		}, reqUnitPullsReader)
		m.Post("/pull/{index}/target_branch", reqUnitPullsReader, repo.UpdatePullRequestTarget)
	}, reqSignIn, context.RepoAssignment, context.RepoMustNotBeArchived())
	// end "/{username}/{reponame}": create or edit issues, pulls, labels, milestones

	m.Group("/{username}/{reponame}", func() { // repo code (at least "code reader")
		m.Group("", func() {
			m.Group("", func() {
				// "GET" requests only need "code reader" permission, "POST" requests need "code writer" permission.
				// Because reader can "fork and edit"
				canWriteToBranch := context.CanWriteToBranch()
				m.Post("/_preview/*", repo.DiffPreviewPost) // read-only, fine with "code reader"
				m.Post("/_fork/*", repo.ForkToEditPost)     // read-only, fork to own repo, fine with "code reader"

				// the path params are used in PrepareCommitFormOptions to construct the correct form action URL
				m.Combo("/{editor_action:_edit}/*").
					Get(repo.EditFile).
					Post(web.Bind[*forms.EditRepoFileForm](), canWriteToBranch, repo.EditFilePost)
				m.Combo("/{editor_action:_new}/*").
					Get(repo.EditFile).
					Post(web.Bind[*forms.EditRepoFileForm](), canWriteToBranch, repo.EditFilePost)
				m.Combo("/{editor_action:_delete}/*").
					Get(repo.DeleteFile).
					Post(web.Bind[*forms.DeleteRepoFileForm](), canWriteToBranch, repo.DeleteFilePost)
				m.Combo("/{editor_action:_upload}/*", repo.MustBeAbleToUpload).
					Get(repo.UploadFile).
					Post(web.Bind[*forms.UploadRepoFileForm](), canWriteToBranch, repo.UploadFilePost)
				m.Combo("/{editor_action:_diffpatch}/*").
					Get(repo.NewDiffPatch).
					Post(web.Bind[*forms.EditRepoFileForm](), canWriteToBranch, repo.NewDiffPatchPost)
				m.Combo("/{editor_action:_cherrypick}/{sha:([a-f0-9]{7,64})}/*").
					Get(repo.CherryPick).
					Post(web.Bind[*forms.CherryPickForm](), canWriteToBranch, repo.CherryPickPost)
			}, context.RepoRefByType(git.RefTypeBranch), repo.WebGitOperationCommonData)
			m.Group("", func() {
				m.Post("/upload-file", repo.UploadFileToServer)
				m.Post("/upload-remove", repo.RemoveUploadFileFromServer)
			}, repo.MustBeAbleToUpload, reqRepoCodeWriter)
		}, repo.MustBeEditable, context.RepoMustNotBeArchived())

		m.Group("/branches", func() {
			m.Group("/_new", func() {
				m.Post("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.CreateBranch)
				m.Post("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.CreateBranch)
				m.Post("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.CreateBranch)
			}, web.Bind[*forms.NewBranchForm]())
			m.Post("/delete", repo.DeleteBranchPost)
			m.Post("/restore", repo.RestoreBranchPost)
			m.Post("/rename", web.Bind[*forms.RenameBranchForm](), repo_setting.RenameBranchPost)
			m.Post("/merge-upstream", repo.MergeUpstream)
		}, context.RepoMustNotBeArchived(), reqRepoCodeWriter, repo.MustBeNotEmpty)

		m.Combo("/fork").Get(repo.Fork).Post(web.Bind[*forms.CreateRepoForm](), repo.ForkPost)
	}, reqSignIn, context.RepoAssignment, reqUnitCodeReader)
	// end "/{username}/{reponame}": repo code

	m.Group("/{username}/{reponame}", func() { // repo tags
		m.Group("/tags", func() {
			m.Get("", context.RepoRefByDefaultBranch() /* for the "commits" tab */, repo.TagsList)
			m.Get(".rss", webAuth.AllowBasic, feedEnabled, repo.TagsListFeedRSS)
			m.Get(".atom", webAuth.AllowBasic, feedEnabled, repo.TagsListFeedAtom)
			m.Get("/list", repo.GetTagList)
		}, ctxDataSet(reqctx.ContextData{"EnableFeed": setting.Other.EnableFeed}))
		m.Post("/tags/delete", reqSignIn, reqRepoCodeWriter, context.RepoMustNotBeArchived(), repo.DeleteTag)
	}, optSignIn, context.RepoAssignment, repo.MustBeNotEmpty, reqUnitCodeReader)
	// end "/{username}/{reponame}": repo tags

	m.Group("/{username}/{reponame}", func() { // repo releases
		m.Group("/releases", func() {
			m.Get("", repo.Releases)
			m.Get(".rss", webAuth.AllowBasic, feedEnabled, repo.ReleasesFeedRSS)
			m.Get(".atom", webAuth.AllowBasic, feedEnabled, repo.ReleasesFeedAtom)
			m.Get("/tag/*", repo.SingleRelease)
			m.Get("/latest", repo.LatestRelease)
		}, ctxDataSet(reqctx.ContextData{"EnableFeed": setting.Other.EnableFeed}))
		m.Get("/releases/attachments/{uuid}", webAuth.AllowBasic, webAuth.AllowOAuth2, repo.GetAttachment)
		m.Get("/releases/download/{vTag}/{fileName}", webAuth.AllowBasic, webAuth.AllowOAuth2, repo.RedirectDownload)
		m.Post("/releases/{id}/reactions/{action}", reqSignIn, context.RepoMustNotBeArchived(), repo.ChangeReleaseReaction)
		m.Group("/releases", func() {
			m.Get("/new", repo.NewRelease)
			m.Post("/new", web.Bind[*forms.NewReleaseForm](), repo.NewReleasePost)
			m.Get("/edit/*", repo.EditRelease)
			m.Post("/edit/*", web.Bind[*forms.EditReleaseForm](), repo.EditReleasePost)
			m.Post("/generate-notes", web.Bind[*forms.GenerateReleaseNotesForm](), repo.GenerateReleaseNotes)
			m.Post("/delete", repo.DeleteRelease)
			m.Post("/attachments", repo.UploadReleaseAttachment)
			m.Post("/attachments/remove", repo.DeletePendingAttachment)
		}, reqSignIn, context.RepoMustNotBeArchived(), reqRepoReleaseWriter)
	}, optSignIn, context.RepoAssignment, repo.MustBeNotEmpty, reqRepoReleaseReader)
	// end "/{username}/{reponame}": repo releases

	m.Group("/{username}/{reponame}", func() { // to maintain compatibility with old attachments
		m.Get("/attachments/{uuid}", webAuth.AllowBasic, webAuth.AllowOAuth2, repo.GetAttachment)
	}, optSignIn, context.RepoAssignment)
	// end "/{username}/{reponame}": compatibility with old attachments

	m.Group("/{username}/{reponame}", func() {
		m.Post("/topics", repo.TopicsPost)
	}, optSignIn, context.RepoAssignment, reqRepoAdmin, context.RepoMustNotBeArchived())

	m.Group("/{username}/{reponame}", func() {
		if setting.Packages.Enabled {
			m.Get("/packages", repo.Packages)
		}
	}, optSignIn, context.RepoAssignment)

	m.Group("/{username}/{reponame}/projects", func() {
		m.Get("", repo.Projects)
		m.Get("/{id}", repo.ViewProject)
		m.Get("/{id}/workflows", repo.ProjectWorkflows)
		m.Get("/{id}/workflows/{workflow_id}", repo.ProjectWorkflows)
		m.Group("", func() {
			m.Get("/new", repo.RenderNewProject)
			m.Post("/new", web.Bind[*forms.CreateProjectForm](), repo.NewProjectPost)
			m.Group("/{id}", func() {
				m.Post("/delete", repo.DeleteProject)

				m.Get("/edit", repo.RenderEditProject)
				m.Post("/edit", web.Bind[*forms.CreateProjectForm](), repo.EditProjectPost)
				m.Post("/{action:open|close}", repo.ChangeProjectStatus)

				addProjectBoardRoutes(m)
				addProjectWorkflowRoutes(m)
			})
		}, reqRepoProjectsWriter, context.RepoMustNotBeArchived())
	}, optSignIn, context.RepoAssignment, reqRepoProjectsReader, repo.MustEnableRepoProjects)
	// end "/{username}/{reponame}/projects"

	m.Group("/{username}/{reponame}/actions", func() {
		m.Get("", actions.List)
		m.Get("/job_queue", actions.JobQueue)
		m.Post("/disable", reqRepoAdmin, actions.DisableWorkflowFile)
		m.Post("/enable", reqRepoAdmin, actions.EnableWorkflowFile)
		m.Post("/run", reqRepoActionsWriter, actions.Run)
		m.Get("/workflow-dispatch-inputs", reqRepoActionsWriter, actions.WorkflowDispatchInputs)
		m.Post("/approve-all-checks", reqRepoActionsWriter, actions.ApproveAllChecks)

		m.Group("/runs/{run}", func() {
			m.Combo("").
				Get(actions.View).
				Post(web.Bind[*actions.ViewRequest](), actions.ViewPost)
			m.Group("/attempts/{attempt}", func() {
				m.Combo("").
					Get(actions.View).
					Post(web.Bind[*actions.ViewRequest](), actions.ViewPost)
			})
			m.Group("/jobs/{job}", func() {
				m.Combo("").
					Get(actions.View).
					Post(web.Bind[*actions.ViewRequest](), actions.ViewPost)
				m.Post("/rerun", reqRepoActionsWriter, actions.Rerun)
				m.Get("/logs", actions.Logs)
			})
			m.Get("/workflow", actions.ViewWorkflowFile)
			m.Post("/cancel", reqRepoActionsWriter, actions.Cancel)
			m.Post("/approve", reqRepoActionsWriter, actions.Approve)
			m.Post("/delete", reqRepoActionsWriter, actions.Delete)
			m.Get("/artifacts/{artifact_name}", actions.ArtifactsDownloadView)
			m.Delete("/artifacts/{artifact_name}", reqRepoActionsWriter, actions.ArtifactsDeleteView)
			m.Post("/rerun", reqRepoActionsWriter, actions.Rerun)
			m.Post("/rerun-failed", reqRepoActionsWriter, actions.RerunFailed)
		})
		// signed-in only: previews render user-generated HTML under the instance domain, keep it from anonymous visitors and crawlers
		m.Group("/artifacts/{artifact_id}/preview", func() {
			m.Get("", actions.ArtifactsPreviewView)
			m.Get("/*", actions.ArtifactsPreviewView)
		}, reqSignIn)
		m.Group("/workflows/{workflow_name}", func() {
			m.Get("/badge.svg", webAuth.AllowBasic, webAuth.AllowOAuth2, actions.GetWorkflowBadge)
		})
	}, optSignIn, context.RepoAssignment, repo.MustBeNotEmpty, reqRepoActionsReader, actions.MustEnableActions)
	// end "/{username}/{reponame}/actions"

	m.Group("/{username}/{reponame}/wiki", func() {
		m.Combo("").
			Get(repo.Wiki).
			Post(context.RepoMustNotBeArchived(), reqSignIn, reqUnitWikiWriter, repo.WikiPost)
		m.Combo("/*").
			Get(repo.Wiki).
			Post(context.RepoMustNotBeArchived(), reqSignIn, reqUnitWikiWriter, repo.WikiPost)
		m.Get("/blob_excerpt/{sha}", repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.ExcerptBlob)
		m.Get("/commit/{sha:[a-f0-9]{7,64}}", repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.SetWhitespaceBehavior, repo.Diff)
		m.Get("/commit/{sha:[a-f0-9]{7,64}}.{ext:patch|diff}", repo.RawDiff)
		m.Get("/raw/*", repo.WikiRaw)
	}, optSignIn, context.RepoAssignment, repo.MustEnableWiki, reqUnitWikiReader, func(ctx *context.Context) {
		ctx.Data["PageIsWiki"] = true
		ctx.Data["CloneButtonOriginLink"] = ctx.Repo.Repository.WikiCloneLink(ctx, ctx.Doer)
	})
	// end "/{username}/{reponame}/wiki"

	m.Group("/{username}/{reponame}/activity", func() {
		// activity has its own permission checks
		m.Get("", repo.Activity)
		m.Get("/{period}", repo.Activity)

		m.Group("", func() {
			m.Group("/contributors", func() {
				m.Get("", repo.Contributors)
				m.Get("/data", repo.ContributorsData)
			})
			m.Group("/code-frequency", func() {
				m.Get("", repo.CodeFrequency)
				m.Get("/data", repo.CodeFrequencyData)
			})
			m.Group("/recent-commits", func() {
				m.Get("", repo.RecentCommits)
				m.Get("/data", repo.CodeFrequencyData) // "recent-commits" also uses the same data as "code-frequency"
			})
		}, reqUnitCodeReader)
	},
		optSignIn, context.RepoAssignment, repo.MustBeNotEmpty,
		context.RequireUnitReader(unit.TypeCode, unit.TypeIssues, unit.TypePullRequests, unit.TypeReleases),
	)
	// end "/{username}/{reponame}/activity"

	m.Group("/{username}/{reponame}", func() {
		m.Get("/{type:pulls}", repo.Issues)
		m.Group("/{type:pulls}/{index}", func() {
			m.Get("", repo.SetEditorconfigIfExists, repo.SetWhitespaceBehavior, repo.GetPullDiffStats, repo.ViewIssue)
			m.Get(".diff", repo.DownloadPullDiff)
			m.Get(".patch", repo.DownloadPullPatch)
			m.Get("/merge_box", repo.ViewPullMergeBox)
			m.Group("/commits", func() {
				m.Get("", repo.SetWhitespaceBehavior, repo.GetPullDiffStats, repo.ViewPullCommits)
				m.Get("/list", repo.GetPullCommits)
				m.Get("/{sha:[a-f0-9]{7,64}}", repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.SetWhitespaceBehavior, repo.SetShowOutdatedComments, repo.ViewPullFilesForSingleCommit)
			})
			m.Post("/merge", context.RepoMustNotBeArchived(), web.Bind[*forms.MergePullRequestForm](), repo.MergePullRequest)
			m.Post("/cancel_auto_merge", context.RepoMustNotBeArchived(), repo.CancelAutoMergePullRequest)
			m.Post("/update", repo.UpdatePullRequest)
			m.Post("/set_allow_maintainer_edit", web.Bind[*forms.UpdateAllowEditsForm](), repo.SetAllowEdits)
			m.Post("/cleanup", context.RepoMustNotBeArchived(), repo.CleanUpPullRequest)
			m.Group("/files", func() {
				m.Get("", repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.SetWhitespaceBehavior, repo.SetShowOutdatedComments, repo.ViewPullFilesForAllCommitsOfPr)
				m.Get("/{shaFrom:[a-f0-9]{7,64}}..{shaTo:[a-f0-9]{7,64}}", repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.SetWhitespaceBehavior, repo.SetShowOutdatedComments, repo.ViewPullFilesForRange)
				m.Group("/reviews", func() {
					m.Get("/new_comment", repo.RenderNewCodeCommentForm)
					m.Post("/comments", web.Bind[*forms.CodeCommentForm](), repo.SetShowOutdatedComments, repo.CreateCodeComment)
					m.Post("/submit", web.Bind[*forms.SubmitReviewForm](), repo.SubmitReview)
				}, reqSignIn, context.RepoMustNotBeArchived())
			})
		})
	}, optSignIn, context.RepoAssignment, repo.MustAllowPulls, reqUnitPullsReader)
	// end "/{username}/{reponame}/pulls/{index}": repo pull request

	m.Group("/{username}/{reponame}", func() {
		m.Group("/activity_author_data", func() {
			m.Get("", repo.ActivityAuthors)
			m.Get("/{period}", repo.ActivityAuthors)
		}, repo.MustBeNotEmpty)

		m.Group("/archive", func() {
			m.Get("/*", repo.Download)
			m.Post("/*", repo.InitiateDownload)
		}, webAuth.AllowBasic, webAuth.AllowOAuth2, repo.MustBeNotEmpty, dlSourceEnabled)

		m.Group("/branches", func() {
			m.Get("/list", repo.GetBranchesList)
			m.Get("", context.RepoRefByDefaultBranch() /* for the "commits" tab */, repo.Branches)
		}, repo.MustBeNotEmpty)

		m.Group("/media", func() {
			m.Get("/blob/{sha}", repo.DownloadByIDOrLFS)
			m.Get("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.SingleDownloadOrLFS)
			m.Get("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.SingleDownloadOrLFS)
			m.Get("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.SingleDownloadOrLFS)
			m.Get("/*", context.RepoRefByType(""), repo.SingleDownloadOrLFS) // "/*" route is deprecated, and kept for backward compatibility
		}, webAuth.AllowBasic, webAuth.AllowOAuth2, repo.MustBeNotEmpty)

		m.Group("/raw", func() {
			m.Get("/blob/{sha}", repo.DownloadByID)
			m.Get("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.SingleDownload)
			m.Get("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.SingleDownload)
			m.Get("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.SingleDownload)
			m.Get("/*", context.RepoRefByType(""), repo.SingleDownload) // "/*" route is deprecated, and kept for backward compatibility
		}, webAuth.AllowBasic, webAuth.AllowOAuth2, repo.MustBeNotEmpty)

		m.Group("/render", func() {
			m.Get("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.RenderFile)
			m.Get("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.RenderFile)
			m.Get("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.RenderFile)
			m.Get("/blob/{sha}", repo.RenderFile)
		}, repo.MustBeNotEmpty)

		m.Group("/commits", func() {
			m.Get("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.RefCommits)
			m.Get("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.RefCommits)
			m.Get("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.RefCommits)
			m.Get("/*", context.RepoRefByType(""), repo.RefCommits) // "/*" route is deprecated, and kept for backward compatibility
		}, repo.MustBeNotEmpty)

		m.Group("/blame", func() {
			m.Get("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.RefBlame)
			m.Get("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.RefBlame)
			m.Get("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.RefBlame)
		}, repo.MustBeNotEmpty)

		m.Get("/blob_excerpt/{sha}", repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.ExcerptBlob)

		m.Group("", func() {
			m.Get("/graph", repo.Graph)
			m.Get("/commit/{sha:([a-f0-9]{7,64})$}", repo.SetEditorconfigIfExists, repo.SetDiffViewStyle, repo.SetWhitespaceBehavior, repo.Diff)
			m.Get("/commit/{sha:([a-f0-9]{7,64})$}/load-branches-and-tags", repo.LoadBranchesAndTags)

			// FIXME: this route `/cherry-pick/{sha}` doesn't seem useful or right, the new code always uses `/_cherrypick/` which could handle branch name correctly
			m.Get("/cherry-pick/{sha:([a-f0-9]{7,64})$}", repo.SetEditorconfigIfExists, context.RepoRefByDefaultBranch(), repo.CherryPick)
		}, repo.MustBeNotEmpty)

		m.Get("/rss/branch/*", context.RepoRefByType(git.RefTypeBranch), webAuth.AllowBasic, feedEnabled, feed.RenderBranchFeedRSS)
		m.Get("/atom/branch/*", context.RepoRefByType(git.RefTypeBranch), webAuth.AllowBasic, feedEnabled, feed.RenderBranchFeedAtom)

		m.Group("/src", func() {
			m.Get("", func(ctx *context.Context) { ctx.Redirect(ctx.Repo.RepoLink) }) // there is no "{owner}/{repo}/src" page, so redirect to "{owner}/{repo}" to avoid 404
			m.Get("/branch/*", context.RepoRefByType(git.RefTypeBranch), repo.Home)
			m.Get("/tag/*", context.RepoRefByType(git.RefTypeTag), repo.Home)
			m.Get("/commit/*", context.RepoRefByType(git.RefTypeCommit), repo.Home)
			m.Get("/*", context.RepoRefByType(""), repo.Home) // "/*" route is deprecated, and kept for backward compatibility
		})
		m.Get("/tree/*", repo.RedirectRepoTreeToSrc)    // redirect "/owner/repo/tree/*" requests to "/owner/repo/src/*"
		m.Get("/blob/*", repo.RedirectRepoBlobToCommit) // redirect "/owner/repo/blob/*" requests to "/owner/repo/src/commit/*"

		m.Get("/forks", repo.Forks)
		m.Get("/commit/{sha:([a-f0-9]{7,64})}.{ext:patch|diff}", repo.MustBeNotEmpty, repo.RawDiff)
		m.Get("/lastcommit/*", context.RepoRefByType(git.RefTypeCommit), repo.LastCommit)
	}, optSignIn, context.RepoAssignment, reqUnitCodeReader)
	// end "/{username}/{reponame}": repo code

	m.Group("/{username}/{reponame}", func() {
		m.Get("/stars", starsEnabled, repo.Stars)
		m.Get("/watchers", repo.Watchers)
		m.Get("/search", reqUnitCodeReader, repo.Search)
		m.Post("/action/{action:star|unstar}", reqSignIn, starsEnabled, repo.ActionStar)
		m.Post("/action/{action:watch|participate|ignore}", reqSignIn, repo.ActionWatch)
		m.Post("/action/watch/options", reqSignIn, repo.ActionWatchOptions)
		m.Post("/action/{action:accept_transfer|reject_transfer}", reqSignIn, repo.ActionTransfer)
	}, optSignIn, context.RepoAssignment)

	// git lfs uses its own jwt key, and it handles the token & auth by itself, it conflicts with the general "OAuth2" auth method
	// pattern: "/{username}/{reponame}/{lfs-paths}": git-lfs support, see also addOwnerRepoGitHTTPRouters
	common.AddOwnerRepoGitLFSRoutes(m, lfsServerEnabled, webAuth.AllowBasic, webAuth.AllowDeployToken, repo.CorsHandler(), optSignInFromAnyOrigin)

	// Some users want to use "web-based git client" to access Gitea's repositories,
	// so the CORS handler and OPTIONS method are used.
	// pattern: "/{username}/{reponame}/{git-paths}": git http support
	addOwnerRepoGitHTTPRouters(m, repo.HTTPGitEnabledHandler, webAuth.AllowBasic, webAuth.AllowOAuth2, webAuth.AllowDeployToken, repo.CorsHandler(), optSignInFromAnyOrigin, context.UserAssignmentWeb())

	m.Group("/notifications", func() {
		m.Get("", user.Notifications)
		m.Get("/subscriptions", user.NotificationSubscriptions)
		m.Get("/watching", user.NotificationWatching)
		m.Post("/status", user.NotificationStatusPost)
		m.Post("/purge", user.NotificationPurgePost)
		m.Post("/purge-page", user.NotificationPurgePagePost)
		m.Get("/new", user.NewAvailable)
	}, reqSignIn)

	if setting.API.EnableSwagger {
		m.Get("/swagger.v1.json", SwaggerV1Json)
		m.Get("/openapi3.v1.json", OpenAPI3Json)
	}

	if !setting.IsProd || setting.IsInE2eTesting() {
		m.Group("/devtest", func() {
			m.Any("", devtest.List)
			m.Any("/fetch-action-test", devtest.FetchActionTest)
			m.Any("/mail-preview", devtest.MailPreview)
			m.Any("/mail-preview/*", devtest.MailPreviewRender)
			m.Any("/mail-preview-embed/*", devtest.MailPreviewEmbed)
			m.Any("/{sub}", devtest.TmplCommon)
			m.Get("/repo-action-view/runs/{run}", devtest.MockActionsView)
			m.Get("/repo-action-view/artifacts/{artifact_name}/preview", devtest.MockActionsArtifactPreview)
			m.Get("/repo-action-view/artifacts/{artifact_name}/preview/*", devtest.MockActionsArtifactPreview)
			m.Get("/repo-action-view/artifacts/{artifact_name}/raw/*", devtest.MockActionsArtifactPreviewRaw)
			m.Get("/repo-action-view/runs/{run}/attempts/{attempt}", devtest.MockActionsView)
			m.Get("/repo-action-view/runs/{run}/jobs/{job}", devtest.MockActionsView)
			m.Post("/repo-action-view/runs/{run}", web.Bind[*actions.ViewRequest](), devtest.MockActionsRunsJobs)
			m.Post("/repo-action-view/runs/{run}/attempts/{attempt}", web.Bind[*actions.ViewRequest](), devtest.MockActionsRunsJobs)
			m.Post("/repo-action-view/runs/{run}/jobs/{job}", web.Bind[*actions.ViewRequest](), devtest.MockActionsRunsJobs)
		})
	}

	m.NotFound(func(w http.ResponseWriter, req *http.Request) {
		ctx := context.GetWebContext(req.Context())
		defer routing.RecordFuncInfo(ctx, routing.GetFuncInfo(ctx.NotFound, "WebNotFound"))()
		ctx.NotFound()
	})
}
