import { docsRouteNames, routePaths } from "../../shared/routes.js";

// The public docs routes (WEB-UDOC-01/02), matched on the normalized request
// path: the WHATWG URL parser resolves "." and ".." segments, including their
// percent-encoded forms, before this check, so "/docs/../gateways" and
// "/docs/%2e%2e/gateways" are checked as the gateway list route. A trailing slash is
// accepted as for every application route, so "/docs/" is the docs home.
const publicDocsPaths = new Set(
  docsRouteNames.flatMap((name) => [routePaths[name], `${routePaths[name]}/`]),
);

export function isPublicDocsRoute(pathname: string): boolean {
  return publicDocsPaths.has(pathname);
}

/** Public web app manifest path (WEB-TERM-11). */
export const webAppManifestPath = "/manifest.webmanifest";

/**
 * True for a GET or HEAD of a public docs route or of the web app manifest
 * (WEB-UDOC-02, WEB-TERM-11). These documents are the same for every reader,
 * so they are served as signed out when the session cannot be read
 * (WEB-UDOC-03).
 */
export function isPublicDocsDocumentRequest(
  method: string,
  pathname: string,
): boolean {
  return (
    (method === "GET" || method === "HEAD") &&
    (isPublicDocsRoute(pathname) || pathname === webAppManifestPath)
  );
}
