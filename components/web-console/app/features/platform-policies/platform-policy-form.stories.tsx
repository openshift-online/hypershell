import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, userEvent, within } from "storybook/test";

import type { PlatformPolicyEvaluation } from "../../application/platform-policies/platform-policy-types";
import type { CedarSnippetId, CedarSnippetValues } from "./cedar-snippets";
import {
  editorFormValues,
  editorTestValues,
  invalidCedar,
  invalidEvaluation,
  validCedar,
  validEvaluation,
} from "./fixtures/platform-policy-editor-fixtures";
import {
  PlatformPolicyFormPage,
  type PlatformPolicyEditorPanel,
} from "./platform-policy-form-page";

function PlatformPolicyFormProductionPreview({
  cedar,
  evaluation,
  initialPanel,
  initialSnippet,
  initialSnippetValues,
  missingDetails = false,
}: {
  cedar: string;
  evaluation: PlatformPolicyEvaluation;
  initialPanel?: PlatformPolicyEditorPanel;
  initialSnippet?: CedarSnippetId;
  initialSnippetValues?: CedarSnippetValues;
  /** Starts with an empty Name and User message (WEB-PADM-16). */
  missingDetails?: boolean;
}) {
  const [values, setValues] = useState(() => ({
    ...editorFormValues(cedar),
    ...(missingDetails ? { name: "", userMessage: "" } : {}),
  }));
  const [testValues, setTestValues] = useState(editorTestValues);
  return (
    <PlatformPolicyFormPage
      cancelHref="/admin/platform-policies"
      evaluation={evaluation}
      evaluationFailed={false}
      initialPanel={initialPanel}
      initialSnippet={initialSnippet}
      initialSnippetValues={initialSnippetValues}
      isEditing={false}
      isEvaluating={false}
      isSaving={false}
      onCancel={() => undefined}
      onSave={() => undefined}
      onTestValuesChange={setTestValues}
      onValuesChange={setValues}
      schemaVersion="v1"
      testValues={testValues}
      values={values}
    />
  );
}

const meta = {
  title: "Production/Administration/Create platform policy",
  component: PlatformPolicyFormProductionPreview,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof PlatformPolicyFormProductionPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: { cedar: validCedar, evaluation: validEvaluation },
};

export const ValidationProblems: Story = {
  args: { cedar: invalidCedar, evaluation: invalidEvaluation },
};

// A submit with missing required details marks each field and moves focus to
// the first invalid one, Name (WEB-PADM-16.01).
export const ValidationFailure: Story = {
  args: {
    cedar: validCedar,
    evaluation: validEvaluation,
    missingDetails: true,
  },
  name: "Validation failure",
  play: async ({ canvasElement }) => {
    const body = within(canvasElement);
    await userEvent.click(body.getByRole("button", { name: "Create policy" }));
    await expect(body.getByText("Enter a name.")).toBeVisible();
    await expect(
      body.getByText("Enter a message for gateway members."),
    ).toBeVisible();
    await expect(body.getByRole("textbox", { name: "Name" })).toHaveFocus();
  },
};

export const Snippets: Story = {
  args: {
    cedar: validCedar,
    evaluation: validEvaluation,
    initialPanel: "snippets",
  },
};

export const AddSnippetRule: Story = {
  args: {
    cedar: validCedar,
    evaluation: validEvaluation,
    initialPanel: "snippets",
    initialSnippet: "cpu-request-range",
    initialSnippetValues: { maximum: "4", minimum: "250m" },
  },
};

export const TestRequest: Story = {
  args: {
    cedar: validCedar,
    evaluation: validEvaluation,
    initialPanel: "test",
  },
};
