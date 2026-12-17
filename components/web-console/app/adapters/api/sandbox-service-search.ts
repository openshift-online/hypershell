// The search box matches service name, sandbox, workspace and host. The API
// takes the collection search language (OSG-SVCX-16, STD-API-02), so the
// text becomes quoted, escaped ilike terms. The text is shortened, by whole
// characters, until the search parameter as the request encodes it stays
// inside the API's 2 KiB request URL bound.
const searchableServiceFields = ["name", "sandbox", "workspace", "host"];
const maxEncodedServiceSearch = 1600;
export function serviceSearchExpression(text: string): string | undefined {
  let chars = Array.from(text.trim()).slice(0, 256);
  while (chars.length > 0) {
    const literal = chars
      .join("")
      .replaceAll("'", "''")
      .replaceAll("\\", "\\\\")
      .replaceAll("%", "\\%")
      .replaceAll("_", "\\_");
    const expression = searchableServiceFields
      .map((field) => `${field} ilike '%${literal}%'`)
      .join(" or ");
    const encoded = new URLSearchParams({ search: expression }).toString();
    if (encoded.length <= maxEncodedServiceSearch) return expression;
    chars = chars.slice(0, -1);
  }
  return undefined;
}
