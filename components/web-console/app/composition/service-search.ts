// The search box matches service name, sandbox, workspace and host. The API
// takes the collection search language (OSG-SVCX-16, STD-API-02), so the
// text becomes quoted, escaped ilike terms. The text is shortened until the
// encoded query stays inside the API's 2 KiB request URL bound.
const searchableServiceFields = ["name", "sandbox", "workspace", "host"];
const maxEncodedServiceSearch = 1600;
export function serviceSearchExpression(text: string): string | undefined {
  let value = text.trim().slice(0, 256);
  while (value) {
    const literal = value
      .replaceAll("'", "''")
      .replaceAll("\\", "\\\\")
      .replaceAll("%", "\\%")
      .replaceAll("_", "\\_");
    const expression = searchableServiceFields
      .map((field) => `${field} ilike '%${literal}%'`)
      .join(" or ");
    if (encodeURIComponent(expression).length <= maxEncodedServiceSearch)
      return expression;
    value = value.slice(0, -1);
  }
  return undefined;
}
