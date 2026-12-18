import { defineMessages } from "react-intl";

/*
 * Copy of the sandbox service authentication article (WEB-UDOC-14). The names
 * HyperShell SSO and Application-managed authentication are the same as on the
 * Services tab (WEB-GLIS-33). Header names, cookie prefixes, the reserved path
 * and status codes are the exact values of OSG-SVCX-13; <code> tags mark them.
 * Placeholders such as the service host are passed as values, never written in
 * a message.
 */
export const serviceAuthMessages = defineMessages({
  title: {
    id: "app.docs.serviceAuth.title",
    defaultMessage: "Sandbox service authentication",
    description: "Title of the sandbox service authentication article",
  },
  description: {
    id: "app.docs.serviceAuth.description",
    defaultMessage:
      "How HyperShell SSO and application-managed authentication protect a sandbox service, and how to build an application or client for each.",
    description: "Subtitle of the sandbox service authentication article",
  },
  overviewTitle: {
    id: "app.docs.serviceAuth.overview.title",
    defaultMessage: "Overview",
    description: "Service authentication article, overview section heading",
  },
  overviewSso: {
    id: "app.docs.serviceAuth.overview.sso",
    defaultMessage:
      "HyperShell SSO is the default for every service. HyperShell admits only signed-in callers and tells the application who they are. Choose it for applications used by people with a Red Hat SSO account.",
    description: "Service authentication article, overview of HyperShell SSO",
  },
  overviewAppManaged: {
    id: "app.docs.serviceAuth.overview.appManaged",
    defaultMessage:
      "With application-managed authentication, HyperShell admits requests without a sign-in. It still applies the header, cookie, host and Origin checks on this page. The application authenticates and authorizes each request itself. Choose it for an application that has its own sign-in or checks its own tokens, for example an API that programs call.",
    description:
      "Service authentication article, overview of application-managed authentication",
  },
  overviewSwitch: {
    id: "app.docs.serviceAuth.overview.switch",
    defaultMessage:
      "Only a gateway owner or administrator can switch a service to application-managed authentication, and each service needs an explicit confirmation on the Services tab of its gateway.",
    description:
      "Service authentication article, who can switch a service and the confirmation",
  },
  compareTitle: {
    id: "app.docs.serviceAuth.compare.title",
    defaultMessage: "Compare the two modes",
    description:
      "Service authentication article, comparison table section heading",
  },
  compareIntro: {
    id: "app.docs.serviceAuth.compare.intro",
    defaultMessage:
      "HyperShell applies this table to every request and response of a service, including the opening HTTP request of a WebSocket connection.",
    description:
      "Service authentication article, comparison table introduction",
  },
  compareLabel: {
    id: "app.docs.serviceAuth.compare.label",
    defaultMessage: "Comparison of the two authentication modes",
    description:
      "Service authentication article, accessible name of the comparison table",
  },
  compareSubject: {
    id: "app.docs.serviceAuth.compare.subject",
    defaultMessage: "Data or decision",
    description:
      "Service authentication article, comparison table column heading of the row headings",
  },
  compareSso: {
    id: "app.docs.serviceAuth.compare.sso",
    defaultMessage: "HyperShell SSO (default)",
    description:
      "Service authentication article, comparison table column heading for HyperShell SSO",
  },
  compareAppManaged: {
    id: "app.docs.serviceAuth.compare.appManaged",
    defaultMessage: "Application-managed authentication",
    description:
      "Service authentication article, comparison table column heading for application-managed authentication",
  },
  rowAdmits: {
    id: "app.docs.serviceAuth.compare.admits",
    defaultMessage: "Who admits requests",
    description: "Service authentication article, comparison table row heading",
  },
  rowAdmitsSso: {
    id: "app.docs.serviceAuth.compare.admits.sso",
    defaultMessage:
      "HyperShell forwards a request only after it verifies the caller's HyperShell sign-in: a browser session or a HyperShell access token. The application still enforces its own permissions.",
    description: "Service authentication article, comparison table cell",
  },
  rowAdmitsAppManaged: {
    id: "app.docs.serviceAuth.compare.admits.appManaged",
    defaultMessage:
      "HyperShell forwards every request, including anonymous ones. The application authenticates and authorizes every request itself.",
    description: "Service authentication article, comparison table cell",
  },
  rowAuthorization: {
    id: "app.docs.serviceAuth.compare.authorization",
    defaultMessage: "The caller's <code>Authorization</code> header",
    description:
      "Service authentication article, comparison table row heading; code marks a header name",
  },
  rowAuthorizationSso: {
    id: "app.docs.serviceAuth.compare.authorization.sso",
    defaultMessage:
      "Used only to sign in to HyperShell. Never forwarded, also after a successful sign-in and also when OpenShell bearer passthrough is enabled.",
    description: "Service authentication article, comparison table cell",
  },
  rowAuthorizationAppManaged: {
    id: "app.docs.serviceAuth.compare.authorization.appManaged",
    defaultMessage:
      "One well-formed <code>Bearer</code> credential is forwarded unchanged. Every other scheme is rejected. HyperShell does not check the credential. The application receives it only when OpenShell bearer passthrough is enabled. A request without one arrives without one.",
    description:
      "Service authentication article, comparison table cell; code marks a scheme name",
  },
  rowIdentity: {
    id: "app.docs.serviceAuth.compare.identity",
    defaultMessage: "<code>X-HyperShell-*</code> headers",
    description:
      "Service authentication article, comparison table row heading; code marks a header name pattern",
  },
  rowIdentitySso: {
    id: "app.docs.serviceAuth.compare.identity.sso",
    defaultMessage:
      "Every such header that the caller sends is removed. HyperShell adds only the identity headers of the signed-in caller.",
    description: "Service authentication article, comparison table cell",
  },
  rowIdentityAppManaged: {
    id: "app.docs.serviceAuth.compare.identity.appManaged",
    defaultMessage:
      "Every such header that the caller sends is removed. HyperShell adds no identity header.",
    description: "Service authentication article, comparison table cell",
  },
  rowForwarded: {
    id: "app.docs.serviceAuth.compare.forwarded",
    defaultMessage:
      "Proxy credentials, forwarded tokens and forwarded identity headers",
    description: "Service authentication article, comparison table row heading",
  },
  rowRemoved: {
    id: "app.docs.serviceAuth.compare.removed",
    defaultMessage: "Removed",
    description:
      "Service authentication article, comparison table cell for headers removed in a mode",
  },
  rowPlatform: {
    id: "app.docs.serviceAuth.compare.platform",
    defaultMessage:
      "Platform cookies and credentials that the HyperShell sign-in creates",
    description: "Service authentication article, comparison table row heading",
  },
  rowNeverForwarded: {
    id: "app.docs.serviceAuth.compare.neverForwarded",
    defaultMessage: "Never forwarded to the application",
    description:
      "Service authentication article, comparison table cell for platform credentials",
  },
  rowCookies: {
    id: "app.docs.serviceAuth.compare.cookies",
    defaultMessage: "Application cookies and <code>Set-Cookie</code>",
    description:
      "Service authentication article, comparison table row heading; code marks a header name",
  },
  rowCookiesBoth: {
    id: "app.docs.serviceAuth.compare.cookies.both",
    defaultMessage:
      "Forwarded and returned when they pass the cookie rules below",
    description:
      "Service authentication article, comparison table cell for application cookies",
  },
  detailTitle: {
    id: "app.docs.serviceAuth.detail.title",
    defaultMessage: "Headers and cookies in detail",
    description:
      "Service authentication article, headers and cookies section heading",
  },
  removedTitle: {
    id: "app.docs.serviceAuth.removed.title",
    defaultMessage: "Removed request headers",
    description:
      "Service authentication article, removed request headers subheading",
  },
  removedIntro: {
    id: "app.docs.serviceAuth.removed.intro",
    defaultMessage:
      "In both modes, HyperShell removes these request headers, matched without regard to case:",
    description:
      "Service authentication article, introduction to the removed headers list",
  },
  removedProxy: {
    id: "app.docs.serviceAuth.removed.proxy",
    defaultMessage: "<code>Proxy-Authorization</code>",
    description:
      "Service authentication article, removed header list item; code marks a header name",
  },
  removedPrefixes: {
    id: "app.docs.serviceAuth.removed.prefixes",
    defaultMessage:
      "<code>X-HyperShell-*</code> and <code>X-Auth-Request-*</code>: every header whose name starts with <code>X-HyperShell-</code> or <code>X-Auth-Request-</code>",
    description:
      "Service authentication article, removed header list item; code marks header name prefixes",
  },
  removedForwarded: {
    id: "app.docs.serviceAuth.removed.forwarded",
    defaultMessage:
      "<code>X-Forwarded-Access-Token</code>, <code>X-Forwarded-User</code>, <code>X-Forwarded-Email</code>, <code>X-Forwarded-Groups</code> and <code>X-Forwarded-Preferred-Username</code>",
    description:
      "Service authentication article, removed header list item; code marks header names",
  },
  removedSso: {
    id: "app.docs.serviceAuth.removed.sso",
    defaultMessage:
      "In HyperShell SSO, HyperShell also removes <code>Authorization</code>. In both modes, HyperShell never copies a platform credential into a header of the forwarded request.",
    description:
      "Service authentication article, Authorization removal in HyperShell SSO; code marks a header name",
  },
  identityTitle: {
    id: "app.docs.serviceAuth.identity.title",
    defaultMessage: "Identity headers in HyperShell SSO",
    description: "Service authentication article, identity headers subheading",
  },
  identityIntro: {
    id: "app.docs.serviceAuth.identity.intro",
    defaultMessage:
      "HyperShell SSO adds these headers to every request that it forwards:",
    description:
      "Service authentication article, introduction to the identity headers list",
  },
  identityUser: {
    id: "app.docs.serviceAuth.identity.user",
    defaultMessage:
      "<code>X-HyperShell-User-ID</code>: the user ID of the signed-in caller, always",
    description:
      "Service authentication article, identity header list item; code marks a header name",
  },
  identityName: {
    id: "app.docs.serviceAuth.identity.name",
    defaultMessage:
      "<code>X-HyperShell-Name</code>: the name of the caller, when the identity provider supplies one",
    description:
      "Service authentication article, identity header list item; code marks a header name",
  },
  identityEmail: {
    id: "app.docs.serviceAuth.identity.email",
    defaultMessage:
      "<code>X-HyperShell-Email</code>: the email address of the caller, only when it is verified",
    description:
      "Service authentication article, identity header list item; code marks a header name",
  },
  authorizationTitle: {
    id: "app.docs.serviceAuth.authorization.title",
    defaultMessage: "The Authorization header",
    description:
      "Service authentication article, Authorization header subheading",
  },
  authorizationSyntax: {
    id: "app.docs.serviceAuth.authorization.syntax",
    defaultMessage:
      "A request can carry at most one <code>Authorization</code> header. Its value is one credential: a scheme, optionally followed by spaces and a token or parameters, with only visible ASCII characters and spaces. In both modes, HyperShell answers <code>400</code> to a request with more than one <code>Authorization</code> header, an empty value or a malformed value, before it forwards anything.",
    description:
      "Service authentication article, Authorization syntax rule; code marks a header name and a status code",
  },
  authorizationScheme: {
    id: "app.docs.serviceAuth.authorization.scheme",
    defaultMessage:
      "In application-managed authentication, HyperShell also answers <code>400</code> to any scheme other than <code>Bearer</code>, and to a <code>Bearer</code> value without exactly one token. The response never repeats the value.",
    description:
      "Service authentication article, supported scheme rule; code marks a status code and a scheme",
  },
  cookiesTitle: {
    id: "app.docs.serviceAuth.cookies.title",
    defaultMessage: "Cookies",
    description: "Service authentication article, cookies subheading",
  },
  cookiesReserved: {
    id: "app.docs.serviceAuth.cookies.reserved",
    defaultMessage:
      "These cookie name prefixes are reserved for the platform on every service host. A name matches when it starts with the prefix, compared without regard to case:",
    description:
      "Service authentication article, introduction to the reserved cookie prefixes",
  },
  cookiesHost: {
    id: "app.docs.serviceAuth.cookies.host",
    defaultMessage:
      "<code>__Host-hs-</code>: the session, CSRF and split cookies of the gateway's sign-in proxy",
    description:
      "Service authentication article, reserved cookie prefix list item; code marks a prefix",
  },
  cookiesProxy: {
    id: "app.docs.serviceAuth.cookies.proxy",
    defaultMessage:
      "<code>_oauth2_proxy</code>: the default cookie names of the sign-in proxy, OAuth2 Proxy",
    description:
      "Service authentication article, reserved cookie prefix list item; code marks a prefix",
  },
  cookiesConsole: {
    id: "app.docs.serviceAuth.cookies.console",
    defaultMessage:
      "<code>hypershell_</code>: the session and sign-in cookies of the web console",
    description:
      "Service authentication article, reserved cookie prefix list item; code marks a prefix",
  },
  cookiesRequests: {
    id: "app.docs.serviceAuth.cookies.requests",
    defaultMessage:
      "On requests, HyperShell removes every reserved cookie from the <code>Cookie</code> header and forwards the other cookies in the order received. When an HTTP/2 client splits the <code>Cookie</code> header into several fields, HyperShell first joins them with a semicolon and a space (<code>; </code>). When the <code>Cookie</code> header cannot be parsed without ambiguity, the application receives no <code>Cookie</code> header.",
    description:
      "Service authentication article, request cookie rules; code marks a header name and a separator",
  },
  cookiesResponses: {
    id: "app.docs.serviceAuth.cookies.responses",
    defaultMessage:
      "On responses, HyperShell drops every <code>Set-Cookie</code> field that sets a cookie with a reserved name, that has a <code>Domain</code> attribute, or that cannot be parsed as one cookie, for example a field with no name, no equals sign, a control character, or a name or value outside the cookie syntax of RFC 6265. It returns every other <code>Set-Cookie</code> field unchanged. Application cookies therefore stay host-only, and no application can set a cookie for another service or for the whole application domain.",
    description:
      "Service authentication article, response cookie rules; code marks a header and an attribute name",
  },
  reservedPath: {
    id: "app.docs.serviceAuth.reservedPath",
    defaultMessage:
      "In both modes, <code>/oauth2</code> and every path under <code>/oauth2/</code> on every service host belong to the gateway's sign-in proxy, with or without a query string. HyperShell never forwards them to the application, so an application cannot serve these paths.",
    description:
      "Service authentication article, reserved path rule; code marks a path prefix",
  },
  origin: {
    id: "app.docs.serviceAuth.origin",
    defaultMessage:
      "In both modes, HyperShell answers <code>403</code> to a request that has more than one <code>Origin</code> header, or whose <code>Origin</code> header is not exactly the origin of the service: https:// followed by the service host.",
    description:
      "Service authentication article, origin check; code marks a status code and a header name",
  },
  ssoTitle: {
    id: "app.docs.serviceAuth.sso.title",
    defaultMessage: "HyperShell SSO: what it does and does not do",
    description:
      "Service authentication article, HyperShell SSO section heading",
  },
  ssoSignIn: {
    id: "app.docs.serviceAuth.sso.signIn",
    defaultMessage:
      "Browser users must sign in with Red Hat SSO before they reach the application. Programs can send a HyperShell access token in the <code>Authorization</code> header instead; HyperShell checks it and removes it.",
    description:
      "Service authentication article, sign-in in HyperShell SSO; code marks a header name",
  },
  ssoPermission: {
    id: "app.docs.serviceAuth.sso.permission",
    defaultMessage:
      "Signing in grants no permission in the application. A signed-in user may have no gateway or workspace membership, so the application must decide what each user may do.",
    description:
      "Service authentication article, sign-in grants no application permission",
  },
  ssoProfile: {
    id: "app.docs.serviceAuth.sso.profile",
    defaultMessage:
      "Every application on a service with HyperShell SSO receives the profile data of each signed-in caller: the user ID always, the name when the identity provider supplies it, and the email only when it is verified.",
    description:
      "Service authentication article, profile data that applications receive",
  },
  ssoTrust: {
    id: "app.docs.serviceAuth.sso.trust",
    defaultMessage:
      "An application can trust the identity headers only for requests that arrive through HyperShell ingress at the service address.",
    description:
      "Service authentication article, when identity headers can be trusted",
  },
  ssoBypassTitle: {
    id: "app.docs.serviceAuth.sso.bypassTitle",
    defaultMessage: "Other paths can carry forged identity headers",
    description:
      "Service authentication article, title of the warning about paths that bypass ingress",
  },
  ssoBypass: {
    id: "app.docs.serviceAuth.sso.bypass",
    defaultMessage:
      "These paths to the workload bypass HyperShell ingress: processes in the same sandbox, port forwarding with the OpenShell CLI, and gateway addresses that a gateway with legacy routing still serves. Requests on these paths can carry forged identity headers.",
    description:
      "Service authentication article, warning about paths that bypass ingress",
  },
  optInsTitle: {
    id: "app.docs.serviceAuth.optIns.title",
    defaultMessage: "Application-managed authentication: two opt-ins",
    description: "Service authentication article, two opt-ins section heading",
  },
  optInsIntro: {
    id: "app.docs.serviceAuth.optIns.intro",
    defaultMessage:
      "A caller's <code>Bearer</code> credential reaches the application only when both of these hold:",
    description:
      "Service authentication article, introduction to the two opt-ins; code marks a scheme",
  },
  optInOpenShell: {
    id: "app.docs.serviceAuth.optIns.openShell",
    defaultMessage:
      "The service owner declared the service in OpenShell with bearer passthrough. The OpenShell default is <code>strip</code>, which removes <code>Authorization</code> before the request reaches the application.",
    description:
      "Service authentication article, the OpenShell opt-in; code marks a mode and a header name",
  },
  optInOpenShellLabel: {
    id: "app.docs.serviceAuth.optIns.openShellLabel",
    defaultMessage: "Declare the service with bearer passthrough",
    description:
      "Service authentication article, label of the OpenShell expose command",
  },
  optInHyperShell: {
    id: "app.docs.serviceAuth.optIns.hyperShell",
    defaultMessage:
      "A gateway owner or administrator switched the service to application-managed authentication on the Services tab of the gateway.",
    description: "Service authentication article, the HyperShell opt-in",
  },
  optInCheck: {
    id: "app.docs.serviceAuth.optIns.check",
    defaultMessage:
      "HyperShell cannot verify the OpenShell setting. To check it, list the services of the sandbox and read the <code>AUTHORIZATION</code> column.",
    description:
      "Service authentication article, how to check the OpenShell setting; code marks a column name",
  },
  optInCheckLabel: {
    id: "app.docs.serviceAuth.optIns.checkLabel",
    defaultMessage: "Check the OpenShell authorization mode",
    description:
      "Service authentication article, label of the OpenShell list command",
  },
  optInBearerOnly: {
    id: "app.docs.serviceAuth.optIns.bearerOnly",
    defaultMessage:
      "Only the <code>Bearer</code> scheme is supported. HyperShell SSO removes <code>Authorization</code> even when bearer passthrough is enabled. Switching modes changes only HyperShell policy and restarts nothing.",
    description:
      "Service authentication article, supported scheme and effects of switching; code marks a scheme and a header name",
  },
  optInReexpose: {
    id: "app.docs.serviceAuth.optIns.reexpose",
    defaultMessage:
      "Exposing the service again, for example to change its OpenShell authorization mode, creates a new declaration revision. This ends the earlier switch to application-managed authentication, and the service needs a new confirmation.",
    description:
      "Service authentication article, exposing a service again ends the earlier switch",
  },
  risksTitle: {
    id: "app.docs.serviceAuth.risks.title",
    defaultMessage: "Application-managed authentication: risks",
    description: "Service authentication article, risks section heading",
  },
  risksReach: {
    id: "app.docs.serviceAuth.risks.reach",
    defaultMessage:
      "The service is reachable from the internet, including by anonymous callers, and HyperShell checks no credential. An endpoint without its own authentication is open to anyone.",
    description: "Service authentication article, reachability risk",
  },
  risksTheft: {
    id: "app.docs.serviceAuth.risks.theft",
    defaultMessage:
      "A credential that reaches the application can be stolen and replayed. Code that runs in the sandbox, including untrusted code, can read every forwarded credential. TLS protects the credential in transit, but the destination application can read it.",
    description: "Service authentication article, token theft and replay risk",
  },
  risksApplication: {
    id: "app.docs.serviceAuth.risks.application",
    defaultMessage:
      "The application must protect every route and every WebSocket handshake.",
    description: "Service authentication article, what the application must do",
  },
  risksClientsIntro: {
    id: "app.docs.serviceAuth.risks.clientsIntro",
    defaultMessage: "Clients must:",
    description:
      "Service authentication article, introduction to the client rules list",
  },
  risksScoped: {
    id: "app.docs.serviceAuth.risks.scoped",
    defaultMessage: "use credentials scoped to the target service",
    description: "Service authentication article, client rule list item",
  },
  risksLifetime: {
    id: "app.docs.serviceAuth.risks.lifetime",
    defaultMessage:
      "restrict the lifetime and audience of a credential where the issuer supports it",
    description: "Service authentication article, client rule list item",
  },
  risksDestination: {
    id: "app.docs.serviceAuth.risks.destination",
    defaultMessage:
      "verify the destination address before they send a credential",
    description: "Service authentication article, client rule list item",
  },
  risksRedirects: {
    id: "app.docs.serviceAuth.risks.redirects",
    defaultMessage: "never forward a credential across a redirect",
    description: "Service authentication article, client rule list item",
  },
  risksPlatformTitle: {
    id: "app.docs.serviceAuth.risks.platformTitle",
    defaultMessage: "Never send platform tokens to the application",
    description:
      "Service authentication article, title of the warning about platform tokens",
  },
  risksPlatform: {
    id: "app.docs.serviceAuth.risks.platform",
    defaultMessage:
      "Never reuse a Red Hat SSO, HyperShell or gateway token as an application credential. HyperShell cannot tell such a token apart from an application token, so it forwards it like any other <code>Bearer</code> credential.",
    description:
      "Service authentication article, warning about platform tokens; code marks a scheme",
  },
  sessionsTitle: {
    id: "app.docs.serviceAuth.sessions.title",
    defaultMessage: "Sessions, CSRF and origin",
    description: "Service authentication article, sessions section heading",
  },
  sessionsSeparate: {
    id: "app.docs.serviceAuth.sessions.separate",
    defaultMessage:
      "The session cookies of the platform and of the application stay separate: the application never receives platform cookies and cannot set them. Each service host keeps its own host-only cookies.",
    description: "Service authentication article, separate session cookies",
  },
  sessionsCsrf: {
    id: "app.docs.serviceAuth.sessions.csrf",
    defaultMessage:
      "HyperShell does not protect the application against cross-site request forgery. An application that relies on cookies for changes still needs its own CSRF protection.",
    description: "Service authentication article, CSRF protection",
  },
  sessionsOrigin: {
    id: "app.docs.serviceAuth.sessions.origin",
    defaultMessage:
      "In both modes, HyperShell rejects a request whose <code>Origin</code> is not the origin of the service.",
    description:
      "Service authentication article, origin rejection; code marks a header name",
  },
  changeTitle: {
    id: "app.docs.serviceAuth.change.title",
    defaultMessage: "Changing or revoking access",
    description: "Service authentication article, change section heading",
  },
  changeApply: {
    id: "app.docs.serviceAuth.change.apply",
    defaultMessage:
      "A mode change applies to new requests once the gateway applies it. Until then, the Services tab shows that the change is being applied. Established streams opened under the earlier mode, such as WebSocket connections, end. A replaced service starts with HyperShell SSO.",
    description: "Service authentication article, when a mode change applies",
  },
  changeRestore: {
    id: "app.docs.serviceAuth.change.restore",
    defaultMessage:
      "To restore HyperShell SSO, select Restore HyperShell SSO in the service row on the Services tab of the gateway, or use hsctl.",
    description:
      "Service authentication article, how to restore HyperShell SSO",
  },
  changeRestoreLabel: {
    id: "app.docs.serviceAuth.change.restoreLabel",
    defaultMessage: "Restore HyperShell SSO with hsctl",
    description: "Service authentication article, label of the hsctl command",
  },
  changeRemove: {
    id: "app.docs.serviceAuth.change.remove",
    defaultMessage:
      "To remove exposure, turn service exposure off for the gateway on its Services tab, or delete the service with the OpenShell CLI.",
    description: "Service authentication article, how to remove exposure",
  },
  changeRotateIntro: {
    id: "app.docs.serviceAuth.change.rotateIntro",
    defaultMessage: "Rotate a credential:",
    description:
      "Service authentication article, introduction to the rotation list",
  },
  changeRotateWrongApp: {
    id: "app.docs.serviceAuth.change.rotateWrongApp",
    defaultMessage: "after it was sent to the wrong application",
    description: "Service authentication article, rotation list item",
  },
  changeRotateAudience: {
    id: "app.docs.serviceAuth.change.rotateAudience",
    defaultMessage:
      "after it was sent to any service with application-managed authentication that is not its audience",
    description: "Service authentication article, rotation list item",
  },
  changeRotatePlatform: {
    id: "app.docs.serviceAuth.change.rotatePlatform",
    defaultMessage:
      "when a platform credential, such as a Red Hat SSO, HyperShell or gateway token, was sent to such a service",
    description: "Service authentication article, rotation list item",
  },
  examplesTitle: {
    id: "app.docs.serviceAuth.examples.title",
    defaultMessage: "Examples",
    description: "Service authentication article, examples section heading",
  },
  examplesIntro: {
    id: "app.docs.serviceAuth.examples.intro",
    defaultMessage:
      "These examples send an application credential to a service with application-managed authentication. Replace each placeholder in angle brackets with your own value, and never paste a real token into a shared command.",
    description: "Service authentication article, examples introduction",
  },
  exampleHttpLabel: {
    id: "app.docs.serviceAuth.examples.httpLabel",
    defaultMessage: "HTTP request with an application token",
    description: "Service authentication article, label of the HTTP example",
  },
  exampleWebSocketLabel: {
    id: "app.docs.serviceAuth.examples.webSocketLabel",
    defaultMessage: "WebSocket opening request with an application token",
    description:
      "Service authentication article, label of the WebSocket example",
  },
  exampleBrowser: {
    id: "app.docs.serviceAuth.examples.browser",
    defaultMessage:
      "Browser WebSocket APIs cannot set an arbitrary <code>Authorization</code> header. A browser client therefore needs a non-browser component, such as a backend that opens the connection, or another mechanism that the application supports.",
    description:
      "Service authentication article, browser WebSocket limitation; code marks a header name",
  },
  exampleCodexTitle: {
    id: "app.docs.serviceAuth.examples.codexTitle",
    defaultMessage: "Connect an OCE client to a Codex app-server in a sandbox",
    description:
      "Service authentication article, heading of the OCE to Codex example",
  },
  exampleCodexServer: {
    id: "app.docs.serviceAuth.examples.codexServer",
    defaultMessage:
      "Start the Codex app-server in the sandbox so that it listens for WebSocket connections on a port and requires an application token on the handshake.",
    description: "Service authentication article, OCE to Codex example step",
  },
  exampleCodexExpose: {
    id: "app.docs.serviceAuth.examples.codexExpose",
    defaultMessage: "Declare the port as a service with bearer passthrough.",
    description: "Service authentication article, OCE to Codex example step",
  },
  exampleCodexSwitch: {
    id: "app.docs.serviceAuth.examples.codexSwitch",
    defaultMessage:
      "On the Services tab of the gateway, switch the service to application-managed authentication.",
    description: "Service authentication article, OCE to Codex example step",
  },
  exampleCodexClient: {
    id: "app.docs.serviceAuth.examples.codexClient",
    defaultMessage:
      "Configure the OCE client to connect to {address} and to send {header} on the WebSocket handshake. The Codex app-server, not HyperShell, rejects a handshake without the token or with a wrong one.",
    description:
      "Service authentication article, OCE to Codex example step; address is the WebSocket address and header the Authorization header, both with placeholders",
  },
  troubleTitle: {
    id: "app.docs.serviceAuth.trouble.title",
    defaultMessage: "Troubleshooting",
    description:
      "Service authentication article, troubleshooting section heading",
  },
  troubleLabel: {
    id: "app.docs.serviceAuth.trouble.label",
    defaultMessage: "Symptoms, causes and fixes",
    description:
      "Service authentication article, accessible name of the troubleshooting table",
  },
  troubleSymptom: {
    id: "app.docs.serviceAuth.trouble.symptom",
    defaultMessage: "Symptom",
    description:
      "Service authentication article, troubleshooting column heading",
  },
  troubleCause: {
    id: "app.docs.serviceAuth.trouble.cause",
    defaultMessage: "Cause and fix",
    description:
      "Service authentication article, troubleshooting column heading",
  },
  troubleRedirect: {
    id: "app.docs.serviceAuth.trouble.redirect",
    defaultMessage: "A redirect to <code>/oauth2/start</code>",
    description:
      "Service authentication article, troubleshooting symptom; code marks a path",
  },
  troubleRedirectFix: {
    id: "app.docs.serviceAuth.trouble.redirectFix",
    defaultMessage:
      "The service uses HyperShell SSO, or the switch to application-managed authentication is still being applied. Sign in, or wait until the Services tab shows the mode in effect.",
    description:
      "Service authentication article, troubleshooting cause and fix",
  },
  troubleUnauthenticated: {
    id: "app.docs.serviceAuth.trouble.unauthenticated",
    defaultMessage: "<code>401</code> from HyperShell",
    description:
      "Service authentication article, troubleshooting symptom; code marks a status code",
  },
  troubleUnauthenticatedFix: {
    id: "app.docs.serviceAuth.trouble.unauthenticatedFix",
    defaultMessage:
      "HyperShell SSO did not find a valid platform credential. Sign in again, or send a valid HyperShell access token.",
    description:
      "Service authentication article, troubleshooting cause and fix",
  },
  troubleApplication: {
    id: "app.docs.serviceAuth.trouble.application",
    defaultMessage: "<code>401</code> or <code>403</code> from the application",
    description:
      "Service authentication article, troubleshooting symptom; code marks status codes",
  },
  troubleApplicationFix: {
    id: "app.docs.serviceAuth.trouble.applicationFix",
    defaultMessage:
      "The application rejected the credential. Check the application token and the rules of the application.",
    description:
      "Service authentication article, troubleshooting cause and fix",
  },
  troubleBadRequest: {
    id: "app.docs.serviceAuth.trouble.badRequest",
    defaultMessage: "<code>400</code>",
    description:
      "Service authentication article, troubleshooting symptom; code marks a status code",
  },
  troubleBadRequestFix: {
    id: "app.docs.serviceAuth.trouble.badRequestFix",
    defaultMessage:
      "The request has a duplicate or malformed <code>Authorization</code> header, or a scheme other than <code>Bearer</code> in application-managed authentication. Send one <code>Authorization</code> header with the <code>Bearer</code> scheme and one token.",
    description:
      "Service authentication article, troubleshooting cause and fix; code marks a header name and a scheme",
  },
  troubleOrigin: {
    id: "app.docs.serviceAuth.trouble.origin",
    defaultMessage: "<code>403</code> from HyperShell",
    description:
      "Service authentication article, troubleshooting symptom; code marks a status code",
  },
  troubleOriginFix: {
    id: "app.docs.serviceAuth.trouble.originFix",
    defaultMessage:
      "The request has an <code>Origin</code> header that is not the origin of the service. Send the request from the service origin or without an <code>Origin</code> header.",
    description:
      "Service authentication article, troubleshooting cause and fix; code marks a header name",
  },
  troubleMisdirected: {
    id: "app.docs.serviceAuth.trouble.misdirected",
    defaultMessage: "<code>421</code>",
    description:
      "Service authentication article, troubleshooting symptom; code marks a status code",
  },
  troubleMisdirectedFix: {
    id: "app.docs.serviceAuth.trouble.misdirectedFix",
    defaultMessage:
      "The TLS server name and the host of the request differ. Connect with the service host as both.",
    description:
      "Service authentication article, troubleshooting cause and fix",
  },
  troubleNotFound: {
    id: "app.docs.serviceAuth.trouble.notFound",
    defaultMessage: "<code>404</code>",
    description:
      "Service authentication article, troubleshooting symptom; code marks a status code",
  },
  troubleNotFoundFix: {
    id: "app.docs.serviceAuth.trouble.notFoundFix",
    defaultMessage:
      "The service host is unknown, withdrawn or not yet served. Check the address on the Services tab, and wait until the service is active.",
    description:
      "Service authentication article, troubleshooting cause and fix",
  },
  troubleMissing: {
    id: "app.docs.serviceAuth.trouble.missing",
    defaultMessage: "A credential or cookie does not reach the application",
    description: "Service authentication article, troubleshooting symptom",
  },
  troubleMissingFix: {
    id: "app.docs.serviceAuth.trouble.missingFix",
    defaultMessage:
      "The service uses HyperShell SSO; the change is not yet applied; the OpenShell authorization mode is <code>strip</code>; the service was exposed again and needs a new confirmation; the client is a browser WebSocket; or the cookie has a reserved name or a <code>Domain</code> attribute.",
    description:
      "Service authentication article, troubleshooting causes; code marks a mode and an attribute name",
  },
});
