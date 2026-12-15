import {
  Label,
  LabelGroup,
  TextInputGroup,
  TextInputGroupMain,
} from "@patternfly/react-core";
import { type KeyboardEvent, type RefObject, useState } from "react";
import { useIntl } from "react-intl";

import { ciTrustMessages as messages } from "./ci-trust-messages";

/**
 * The multi-value event name input of WEB-CIT-09 (a PatternFly
 * `TextInputGroup` with a `LabelGroup`): the user types a name and adds it
 * with Enter or a comma; a typed name is also added when focus leaves the
 * input, so a submit never loses it. Each name is a removable label whose
 * remove control names the event. The console keeps no list of GitHub events and
 * offers no suggestions. Every add and remove is announced (WEB-CIT-13).
 */
export function CiTrustEventsInput({
  describedBy,
  events,
  id,
  inputRef,
  isDisabled,
  isInvalid,
  onChange,
}: {
  describedBy?: string;
  events: readonly string[];
  id: string;
  inputRef: RefObject<HTMLInputElement | null>;
  isDisabled?: boolean;
  isInvalid?: boolean;
  onChange: (events: readonly string[]) => void;
}) {
  const intl = useIntl();
  const [text, setText] = useState("");
  const [announcement, setAnnouncement] = useState("");

  const add = (raw: string) => {
    const names = raw
      .split(",")
      .map((name) => name.trim())
      .filter((name) => name.length > 0);
    if (names.length === 0) {
      return;
    }
    onChange([...events, ...names]);
    setAnnouncement(
      names
        .map((event) => intl.formatMessage(messages.eventAdded, { event }))
        .join(" "),
    );
  };

  const remove = (index: number) => {
    const event = events[index];
    if (event === undefined) {
      return;
    }
    onChange(events.filter((_name, position) => position !== index));
    setAnnouncement(intl.formatMessage(messages.eventRemoved, { event }));
    inputRef.current?.focus();
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      // Enter adds the typed name and never submits the form.
      event.preventDefault();
      add(text);
      setText("");
    }
  };

  return (
    <>
      <TextInputGroup isDisabled={isDisabled}>
        <TextInputGroupMain
          aria-label={intl.formatMessage(messages.eventsInput)}
          innerRef={inputRef}
          inputId={id}
          inputProps={{
            "aria-describedby": describedBy,
            "aria-invalid": isInvalid ? true : undefined,
            // On the input only, so Enter on a label's remove control still
            // removes the label.
            onKeyDown,
          }}
          // A typed name that was not added yet is added when focus leaves the
          // input (for example to the submit action), so it is sent.
          onBlur={() => {
            add(text);
            setText("");
          }}
          onChange={(_event, value) => {
            if (value.includes(",")) {
              add(value);
              setText("");
              return;
            }
            setText(value);
          }}
          value={text}
        >
          {events.length > 0 ? (
            <LabelGroup
              aria-label={intl.formatMessage(messages.eventsListLabel)}
              numLabels={events.length}
            >
              {events.map((event, index) => (
                <Label
                  closeBtnAriaLabel={intl.formatMessage(messages.removeEvent, {
                    event,
                  })}
                  key={`${event}-${String(index)}`}
                  onClose={
                    isDisabled
                      ? undefined
                      : () => {
                          remove(index);
                        }
                  }
                  variant="outline"
                >
                  {event}
                </Label>
              ))}
            </LabelGroup>
          ) : null}
        </TextInputGroupMain>
      </TextInputGroup>
      <div aria-live="polite" className="pf-v6-screen-reader" role="status">
        {announcement}
      </div>
    </>
  );
}
