import {
  Alert,
  Button,
  ClipboardCopyButton,
  InputGroup,
  InputGroupItem,
  Stack,
  StackItem,
  TextInput,
} from "@patternfly/react-core";
import { EyeIcon, EyeSlashIcon } from "@patternfly/react-icons";
import { useId, useState } from "react";
import { useIntl } from "react-intl";

import { messages } from "../messages";

/**
 * A one-time client secret: hidden by default, with named reveal and copy
 * controls (WEB-UIEX-05, WEB-PSA-11). Copy success and failure are announced
 * through a polite live region. The secret is held by the caller's local
 * component state only.
 */
export function SecretValueField({ secret }: { secret: string }) {
  const intl = useIntl();
  const id = useId();
  const [isVisible, setIsVisible] = useState(false);
  const [copyResult, setCopyResult] = useState<"copied" | "failed">();

  const copySecret = async () => {
    try {
      await navigator.clipboard.writeText(secret);
      setCopyResult("copied");
    } catch {
      setCopyResult("failed");
    }
  };

  return (
    <Stack hasGutter>
      <StackItem>
        <InputGroup>
          <InputGroupItem isFill>
            <TextInput
              aria-label={intl.formatMessage(messages.clientSecret)}
              id={id}
              readOnlyVariant="default"
              type={isVisible ? "text" : "password"}
              value={secret}
            />
          </InputGroupItem>
          <InputGroupItem>
            <Button
              aria-label={intl.formatMessage(
                isVisible
                  ? messages.hideClientSecret
                  : messages.showClientSecret,
              )}
              icon={
                isVisible ? (
                  <EyeSlashIcon aria-hidden />
                ) : (
                  <EyeIcon aria-hidden />
                )
              }
              onClick={() => {
                setIsVisible((visible) => !visible);
              }}
              variant="control"
            />
          </InputGroupItem>
          <InputGroupItem>
            <ClipboardCopyButton
              aria-label={intl.formatMessage(messages.copyClientSecret)}
              id={`${id}-copy`}
              onClick={() => {
                void copySecret();
              }}
              onTooltipHidden={() => {
                // A copy failure stays visible until the next copy attempt.
                setCopyResult((current) =>
                  current === "copied" ? undefined : current,
                );
              }}
            >
              {intl.formatMessage(
                copyResult === "copied" ? messages.copied : messages.copy,
              )}
            </ClipboardCopyButton>
          </InputGroupItem>
        </InputGroup>
      </StackItem>
      <StackItem>
        <div aria-live="polite" className="pf-v6-screen-reader" role="status">
          {copyResult === "copied" ? intl.formatMessage(messages.copied) : ""}
        </div>
      </StackItem>
      {copyResult === "failed" ? (
        <StackItem>
          <Alert
            isInline
            isLiveRegion
            title={intl.formatMessage(messages.serviceAccountCopyFailed)}
            variant="danger"
          />
        </StackItem>
      ) : null}
    </Stack>
  );
}
