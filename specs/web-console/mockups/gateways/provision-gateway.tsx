import "@patternfly/react-core/dist/styles/base.css";

import {
  ActionGroup,
  Alert,
  Breadcrumb,
  BreadcrumbItem,
  Button,
  Card,
  CardBody,
  CardHeader,
  CardTitle,
  Content,
  ExpandableSection,
  Form,
  FormGroup,
  FormHelperText,
  FormSection,
  Grid,
  GridItem,
  HelperText,
  HelperTextItem,
  Label,
  LabelGroup,
  List,
  ListItem,
  PageSection,
  Radio,
  Skeleton,
  Stack,
  StackItem,
  TextInput,
  Title,
} from "@patternfly/react-core";
import { SlidersHIcon, StarIcon } from "@patternfly/react-icons";
import { useState } from "react";

import awsLogo from "./assets/aws-logo.svg";
import ibmCloudLogo from "./assets/ibm-cloud.svg";
import { MockupShell } from "../shell/mockup-template";
import "./provision-gateway.css";

type Provider = "aws" | "ibm";
type YesNo = "yes" | "no";

/*
 * Design-review states of the provision form: availability loading and
 * availability error (WEB-PLC-04), validation failure (WEB-PLC-06),
 * submitting, and the generic and permission-denied API failures
 * (WEB-PLC-13).
 */
export type ProvisionGatewayState =
  | "initial"
  | "availability-loading"
  | "availability-error"
  | "validation-failure"
  | "submitting"
  | "api-failure"
  | "permission-denied";

type ApiFailure = "denied" | "generic";

const nameFieldId = "chunky-gateway-name";
const networkFieldId = "chunky-internal-services";
const providerFieldId = "chunky-provider";
const requiredFieldError = "This field is required.";
const availabilityUncheckedReason = "Availability could not be checked.";
const kataUnavailableReason =
  "Kata isn't available for the selected placement.";

type ChoiceOption = {
  description?: string;
  disabledReason?: string;
  label: string;
  value: string;
};

function focusField(id: string) {
  document.getElementById(id)?.focus();
}

/*
 * One radio group. A disabled choice shows its reason as visible text below
 * the choice and references it as the choice's accessible description
 * (WEB-PLC-04.08, WEB-PLC-10).
 */
function ChoiceQuestion({
  error,
  id,
  label,
  onChange,
  options,
  value,
}: {
  error?: string;
  id: string;
  label: string;
  onChange: (value: string) => void;
  options: ChoiceOption[];
  value: string | undefined;
}) {
  const errorId = `${id}-error`;
  return (
    <FormGroup
      aria-describedby={error ? errorId : undefined}
      fieldId={id}
      isRequired
      isStack
      label={label}
      role="radiogroup"
    >
      {options.map((option) => {
        const reasonId = `${id}-${option.value}-reason`;
        return (
          <Radio
            aria-describedby={option.disabledReason ? reasonId : undefined}
            description={
              option.disabledReason ? (
                <span id={reasonId}>{option.disabledReason}</span>
              ) : undefined
            }
            id={`${id}-${option.value}`}
            isChecked={value === option.value}
            isDisabled={option.disabledReason !== undefined}
            key={option.value}
            label={
              option.description
                ? `${option.label} (${option.description})`
                : option.label
            }
            name={id}
            onChange={() => onChange(option.value)}
            value={option.value}
          />
        );
      })}
      {error ? (
        <FormHelperText>
          <HelperText>
            <HelperTextItem id={errorId} variant="error">
              {error}
            </HelperTextItem>
          </HelperText>
        </FormHelperText>
      ) : null}
    </FormGroup>
  );
}

/*
 * Placeholders in the place and shape of the placement questions while
 * availability loads (WEB-PLC-04.06): a label line and one line per choice,
 * then the Advanced options toggle. They keep the space of the loaded
 * choices, so the layout does not shift when availability arrives.
 */
function PlacementChoicesSkeleton() {
  return (
    <Stack hasGutter>
      <StackItem>
        <Skeleton
          fontSize="sm"
          screenreaderText="Loading placement availability"
          width="70%"
        />
      </StackItem>
      <StackItem>
        <Skeleton fontSize="sm" width="15%" />
      </StackItem>
      <StackItem>
        <Skeleton fontSize="sm" width="35%" />
      </StackItem>
      <StackItem>
        <Skeleton fontSize="sm" width="25%" />
      </StackItem>
      <StackItem>
        <Skeleton fontSize="sm" width="30%" />
      </StackItem>
      <StackItem>
        <Skeleton fontSize="sm" width="60%" />
      </StackItem>
      <StackItem>
        <Skeleton fontSize="sm" width="40%" />
      </StackItem>
      <StackItem>
        <Skeleton fontSize="sm" width="20%" />
      </StackItem>
    </Stack>
  );
}

function RecommendationCard({
  description,
  features,
  provider,
  recommended,
  specialized,
  title,
}: {
  description: string;
  features: string[];
  provider: Provider;
  recommended?: boolean;
  specialized?: boolean;
  title: string;
}) {
  const featureColors = {
    AWS: "orange",
    "IBM Cloud": "purple",
    Kata: "green",
    "VPN required": "blue",
    Public: "teal",
  } as const;

  return (
    <Card className="gateway-set-card--recommended">
      <CardHeader>
        <CardTitle>
          <span className="gateway-set-card-title">{title}</span>
          {recommended ? (
            <Label color="green" icon={<StarIcon />} isCompact>
              Recommended
            </Label>
          ) : null}
          {specialized ? (
            <Label color="grey" icon={<SlidersHIcon />} isCompact>
              Specialized
            </Label>
          ) : null}
        </CardTitle>
      </CardHeader>
      <CardBody>
        <LabelGroup aria-label="Gateway set features" isCompact>
          {features.map((feature) => (
            <Label
              color={featureColors[feature as keyof typeof featureColors]}
              isCompact
              key={feature}
            >
              {feature}
            </Label>
          ))}
        </LabelGroup>
        <img
          alt={provider === "aws" ? "Amazon Web Services" : "IBM Cloud"}
          className={
            provider === "aws"
              ? "card-provider-icon card-provider-icon-aws"
              : "card-provider-icon card-provider-icon-ibm"
          }
          height="40"
          src={provider === "aws" ? awsLogo : ibmCloudLogo}
        />
        <p className="gateway-set-card-description">{description}</p>
      </CardBody>
    </Card>
  );
}

export function ProvisionGatewayForm({
  localDevelopmentOnly = false,
  state = "initial",
}: {
  localDevelopmentOnly?: boolean;
  state?: ProvisionGatewayState;
}) {
  const availability =
    state === "availability-loading"
      ? "loading"
      : state === "availability-error"
        ? "error"
        : "loaded";
  // Submitting and the API failures keep the values the user entered.
  const hasEnteredValues =
    state === "submitting" ||
    state === "api-failure" ||
    state === "permission-denied";
  const [kata, setKata] = useState<YesNo>("no");
  const [name, setName] = useState(hasEnteredValues ? "payments-gateway" : "");
  const [network, setNetwork] = useState<YesNo | undefined>(
    availability === "error" ? undefined : "no",
  );
  const [provider, setProvider] = useState<Provider | undefined>(
    availability === "error" || state === "validation-failure"
      ? undefined
      : "ibm",
  );
  const [showErrors, setShowErrors] = useState(state === "validation-failure");
  const [isSubmitting, setIsSubmitting] = useState(state === "submitting");
  const [apiFailure, setApiFailure] = useState<ApiFailure | undefined>(
    state === "api-failure"
      ? "generic"
      : state === "permission-denied"
        ? "denied"
        : undefined,
  );

  const isAws = provider === "aws";
  const isVpn = network === "yes";
  const isPlacementLoaded = availability === "loaded";
  const nameError = name.trim() === "" ? requiredFieldError : undefined;
  const providerError =
    !localDevelopmentOnly && isPlacementLoaded && provider === undefined
      ? requiredFieldError
      : undefined;
  // Invalid fields in form order; each entry links to the field to fix.
  const invalidFields = [
    ...(nameError
      ? [{ error: nameError, focusId: nameFieldId, label: "Gateway name" }]
      : []),
    ...(providerError
      ? [
          {
            error: providerError,
            focusId: `${providerFieldId}-${isVpn ? "aws" : "ibm"}`,
            label: "Cloud provider",
          },
        ]
      : []),
  ];
  const visibleErrors = showErrors ? invalidFields : [];
  const showNameError = showErrors && nameError !== undefined;
  const recommendation =
    isPlacementLoaded && !localDevelopmentOnly && provider !== undefined
      ? {
          description: isVpn
            ? "For gateways that need to reach GitLab and other internal Red Hat services."
            : kata === "yes"
              ? "For workloads that require special security considerations."
              : isAws
                ? "For publicly accessible workloads that rely heavily on AWS services or data."
                : "General-purpose workloads with no special network or data needs.",
          features: [
            isVpn ? "VPN required" : "Public",
            ...(kata === "yes" ? ["Kata"] : []),
            isAws ? "AWS" : "IBM Cloud",
          ],
          provider,
          recommended: !isVpn && !isAws && kata === "no",
          specialized: kata === "yes",
          title: `${isVpn ? "VPN" : "Public"}${kata === "yes" ? " Kata" : ""} ${isAws ? "AWS" : "IBM Cloud"}`,
        }
      : undefined;

  const cloudPlacement = (
    <>
      <ChoiceQuestion
        id={networkFieldId}
        label="Does the gateway need to reach GitLab or other internal Red Hat services?"
        onChange={(value) => {
          setNetwork(value === "yes" ? "yes" : "no");
          if (value === "yes") {
            setKata("no");
            setProvider("aws");
          } else {
            setProvider("ibm");
          }
        }}
        options={[
          {
            disabledReason: isPlacementLoaded
              ? undefined
              : availabilityUncheckedReason,
            label: "No",
            value: "no",
          },
          {
            description: "Requires Red Hat VPN",
            disabledReason: isPlacementLoaded
              ? undefined
              : availabilityUncheckedReason,
            label: "Yes",
            value: "yes",
          },
        ]}
        value={network}
      />
      <ChoiceQuestion
        error={showErrors ? providerError : undefined}
        id={providerFieldId}
        label="Cloud provider"
        onChange={(value) => setProvider(value === "aws" ? "aws" : "ibm")}
        options={[
          {
            description: "default",
            disabledReason: !isPlacementLoaded
              ? availabilityUncheckedReason
              : isVpn
                ? "This option isn't available behind VPN."
                : undefined,
            label: "IBM",
            value: "ibm",
          },
          {
            description:
              "For workloads that rely heavily on AWS services or data",
            disabledReason: !isPlacementLoaded
              ? availabilityUncheckedReason
              : isVpn
                ? undefined
                : "This option isn't available with Public network access.",
            label: "AWS",
            value: "aws",
          },
        ]}
        value={provider}
      />
    </>
  );

  const localPlacement = (
    <FormGroup
      fieldId="chunky-local-development"
      isRequired
      label="Local development"
      role="radiogroup"
    >
      <Radio
        id="chunky-kind"
        isChecked
        label="Use Kind"
        name="chunky-local-development"
        onChange={() => undefined}
        value="provider/kind"
      />
    </FormGroup>
  );

  return (
    <Grid hasGutter>
      <GridItem md={7}>
        <Form
          aria-label="Provision gateway"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            setApiFailure(undefined);
            setShowErrors(true);
            const firstInvalid = invalidFields.at(0);
            if (firstInvalid) {
              focusField(firstInvalid.focusId);
              return;
            }
            setIsSubmitting(true);
          }}
        >
          {visibleErrors.length > 0 ? (
            <Alert
              isInline
              role="alert"
              title={
                visibleErrors.length === 1
                  ? "Fix 1 field before you continue"
                  : `Fix ${String(visibleErrors.length)} fields before you continue`
              }
              variant="danger"
            >
              <List>
                {visibleErrors.map((field) => (
                  <ListItem key={field.focusId}>
                    <Button
                      component="a"
                      href={`#${field.focusId}`}
                      isInline
                      onClick={(event) => {
                        event.preventDefault();
                        focusField(field.focusId);
                      }}
                      variant="link"
                    >
                      {field.label}: {field.error}
                    </Button>
                  </ListItem>
                ))}
              </List>
            </Alert>
          ) : null}
          {apiFailure === "generic" ? (
            <Alert
              isInline
              role="alert"
              title="Gateway not provisioned"
              variant="danger"
            >
              Check the values and try again.
            </Alert>
          ) : null}
          {apiFailure === "denied" ? (
            <Alert
              isInline
              role="alert"
              title="You don't have permission to provision gateways"
              variant="danger"
            >
              You do not have permission to do this. Ask a platform admin for
              help.
            </Alert>
          ) : null}
          <FormGroup fieldId={nameFieldId} isRequired label="Gateway name">
            <TextInput
              aria-describedby={
                showNameError ? `${nameFieldId}-error` : undefined
              }
              id={nameFieldId}
              isDisabled={isSubmitting}
              isRequired
              onChange={(_event, value) => setName(value)}
              validated={showNameError ? "error" : "default"}
              value={name}
            />
            {showNameError ? (
              <FormHelperText>
                <HelperText>
                  <HelperTextItem id={`${nameFieldId}-error`} variant="error">
                    {nameError}
                  </HelperTextItem>
                </HelperText>
              </FormHelperText>
            ) : null}
          </FormGroup>
          {availability === "error" ? (
            <Alert
              isInline
              title="Couldn't load placement availability. Cloud placement is disabled until availability can be verified."
              variant="warning"
            />
          ) : null}
          {availability === "loading" ? <PlacementChoicesSkeleton /> : null}
          {availability !== "loading" && localDevelopmentOnly
            ? localPlacement
            : null}
          {availability !== "loading" && !localDevelopmentOnly
            ? cloudPlacement
            : null}
          {recommendation ? (
            <ExpandableSection toggleText="Advanced options">
              <FormSection>
                <ChoiceQuestion
                  id="chunky-kata"
                  label="Is Kata required?"
                  onChange={(value) => setKata(value === "yes" ? "yes" : "no")}
                  options={[
                    {
                      disabledReason:
                        isVpn || isAws ? kataUnavailableReason : undefined,
                      label: "Yes, use Kata",
                      value: "yes",
                    },
                    {
                      label: "No, use the default runtime",
                      value: "no",
                    },
                  ]}
                  value={kata}
                />
              </FormSection>
            </ExpandableSection>
          ) : null}
          <ActionGroup>
            <Button
              isDisabled={isSubmitting}
              isLoading={isSubmitting}
              spinnerAriaValueText={
                isSubmitting ? "Provisioning gateway" : undefined
              }
              type="submit"
              variant="primary"
            >
              Provision gateway
            </Button>
            <Button isDisabled={isSubmitting} type="button" variant="link">
              Cancel
            </Button>
          </ActionGroup>
        </Form>
      </GridItem>
      {recommendation ? (
        <GridItem md={5}>
          <RecommendationCard {...recommendation} />
        </GridItem>
      ) : null}
    </Grid>
  );
}

export function ProvisionGatewayPageSurface({
  localDevelopmentOnly = false,
  state = "initial",
}: {
  localDevelopmentOnly?: boolean;
  state?: ProvisionGatewayState;
}) {
  return (
    <>
      <PageSection
        data-page-region="header"
        hasBodyWrapper={false}
        variant="default"
      >
        <Content>
          <Title headingLevel="h1" size="2xl">
            Provision gateway
          </Title>
          <p>Configure a new OpenShell gateway.</p>
        </Content>
      </PageSection>
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="secondary"
      >
        <ProvisionGatewayForm
          localDevelopmentOnly={localDevelopmentOnly}
          state={state}
        />
      </PageSection>
    </>
  );
}

export function ProvisionGatewayMockup({
  localDevelopmentOnly = false,
  state = "initial",
}: {
  localDevelopmentOnly?: boolean;
  state?: ProvisionGatewayState;
}) {
  return (
    <MockupShell
      activeSection="gateways"
      breadcrumb={
        <Breadcrumb>
          <BreadcrumbItem to="/gateways">OpenShell gateways</BreadcrumbItem>
          <BreadcrumbItem isActive>Provision gateway</BreadcrumbItem>
        </Breadcrumb>
      }
    >
      <ProvisionGatewayPageSurface
        localDevelopmentOnly={localDevelopmentOnly}
        state={state}
      />
    </MockupShell>
  );
}
