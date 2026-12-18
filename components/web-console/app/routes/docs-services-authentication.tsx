import { ServiceAuthenticationPage } from "../features/docs/service-authentication-page";
import { createPageMeta } from "../lib/page-meta";

export const meta = createPageMeta(
  "app.docs.serviceAuth.title",
  "app.docs.serviceAuth.description",
);

export default function DocsServicesAuthenticationRoute() {
  return <ServiceAuthenticationPage />;
}
