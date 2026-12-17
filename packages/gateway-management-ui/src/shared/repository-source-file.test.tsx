import { render, screen } from "@testing-library/react";
import { IntlProvider } from "react-intl";
import { describe, expect, it } from "vitest";

import type { RepositorySourceLinks } from "../application/repository-source-links";
import { RepositorySourceFile } from "./repository-source-file";

const commit = "0123456789abcdef0123456789abcdef01234567";
const base = "https://github.com/openshift-online/hypershell";
const path = ".hypershell/base/platform/fullsend-hosted-psa.yaml";
const viewUrl = `${base}/blob/${commit}/${path}`;
const editUrl = `${base}/edit/main/${path}`;

const fileLinks: RepositorySourceLinks = {
  editUrl,
  kind: "file",
  path,
  viewUrl,
};

function renderLinks(links: RepositorySourceLinks) {
  return render(
    <IntlProvider locale="en">
      <RepositorySourceFile links={links} />
    </IntlProvider>,
  );
}

describe("RepositorySourceFile", () => {
  // Verifies: WEB-UIEX-10.01
  it("shows the path as code text and never as a link", () => {
    const { container } = renderLinks(fileLinks);

    const code = container.querySelector("code");
    expect(code?.textContent).toBe(path);
    expect(code?.closest("a")).toBeNull();
    expect(screen.getByText(/^Declared in/u)).toBeTruthy();
  });

  // Verifies: WEB-UIEX-10.01
  it("puts the view link before the edit link with new-tab attributes", () => {
    renderLinks(fileLinks);

    const links = screen.getAllByRole("link");
    expect(links.map((link) => link.textContent)).toEqual([
      "View file",
      "Edit file",
    ]);
    expect(links.map((link) => link.getAttribute("href"))).toEqual([
      viewUrl,
      editUrl,
    ]);
    for (const link of links) {
      expect(link.getAttribute("target")).toBe("_blank");
      expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    }
  });

  // Verifies: WEB-UIEX-10.01
  it("names the action, the file path, and the new tab", () => {
    renderLinks(fileLinks);

    expect(
      screen.getByRole("link", {
        name: "View file .hypershell/base/platform/fullsend-hosted-psa.yaml in the repository (opens in a new tab)",
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", {
        name: "Edit file .hypershell/base/platform/fullsend-hosted-psa.yaml in the repository (opens in a new tab)",
      }),
    ).toBeTruthy();
  });

  // Verifies: WEB-UIEX-10
  it("shows only the links that the function returns", () => {
    renderLinks({ ...fileLinks, editUrl: null });

    const links = screen.getAllByRole("link");
    expect(links.map((link) => link.textContent)).toEqual(["View file"]);
  });

  // Verifies: WEB-UIEX-10.02
  it("says that no file declares the resource and links the import root", () => {
    const { container } = renderLinks({
      importRoot: ".hypershell",
      kind: "import_root",
      viewUrl: `${base}/tree/${commit}/.hypershell`,
    });

    expect(
      screen.getByText(
        "No file of the repository declares this resource, for example because a remote base or a generator produces it.",
      ),
    ).toBeTruthy();
    const links = screen.getAllByRole("link");
    expect(links).toHaveLength(1);
    const [link] = links;
    expect(link?.textContent).toBe("View import root");
    expect(link?.getAttribute("href")).toBe(
      `${base}/tree/${commit}/.hypershell`,
    );
    expect(link?.getAttribute("target")).toBe("_blank");
    expect(link?.getAttribute("rel")).toBe("noopener noreferrer");
    expect(
      screen.getByRole("link", {
        name: "View import root .hypershell in the repository (opens in a new tab)",
      }),
    ).toBe(link);
    expect(container.querySelector("code")).toBeNull();
  });

  // Verifies: WEB-UIEX-10
  it("renders nothing when the function returns no link", () => {
    const { container } = renderLinks({ kind: "none" });

    expect(container.textContent).toBe("");
    expect(screen.queryByRole("link")).toBeNull();
  });
});
