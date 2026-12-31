package governance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

const issueTrackingRule = "issue-tracking"

const prSummarySection = "summary"
const prVerificationSection = "test plan"

type prConfigurationError string

func (e prConfigurationError) Error() string { return string(e) }

type prBodyInput struct {
	body, repository, number string
	exempt                   bool
}

func (c *checker) prBody(ctx context.Context) (Report, error) {
	input, err := c.prBodyInput()
	if err != nil {
		return prBodyError(err)
	}
	if input.exempt && c.request.Mode != ClosingAudit {
		report := finish(nil)
		report.Text = "pr-body-guard: exempt trusted automation\n"
		return report, nil
	}
	var lookup prIssueLookup
	if c.request.IssuesFile != "" {
		lookup, err = prFixtureLookup(c.request.IssuesFile)
	} else {
		lookup, err = prGitHubLookup(input.repository, os.Getenv("GH_TOKEN"))
	}
	if err != nil {
		return prBodyError(err)
	}
	if c.request.Mode == ClosingAudit {
		text, auditErr := prOpenIssueReport(ctx, input.body, lookup, input.number)
		if auditErr != nil {
			return prBodyError(auditErr)
		}
		if c.request.SummaryFile != "" {
			if writeErr := prWriteSummary(c.request.SummaryFile, text); writeErr != nil {
				return prBodyError(writeErr)
			}
			text = ""
		}
		report := finish(nil)
		report.Text = text
		return report, nil
	}
	findings, err := validatePRBody(ctx, input.body, lookup, input.repository)
	if err != nil {
		return prBodyError(err)
	}
	return finish(findings), nil
}

func prBodyError(err error) (Report, error) {
	if _, expected := errors.AsType[prConfigurationError](err); !expected {
		return Report{}, err
	}
	report := finish([]Finding{finding("pr-body-configuration", err.Error(), "")})
	report.ExitCode = 2
	return report, nil
}

func (c *checker) prBodyInput() (prBodyInput, error) {
	name := c.request.EventPath
	if name == "" {
		name = os.Getenv("GITHUB_EVENT_PATH")
	}
	if name == "" {
		if c.request.Repository != "" || c.request.Body != "" {
			return prBodyInput{body: c.request.Body, repository: c.request.Repository, number: "unknown"}, nil
		}
		return prBodyInput{}, prConfigurationError("GITHUB_EVENT_PATH or --event-path is required")
	}
	event, err := prJSONFile(name, "event payload", false)
	if err != nil {
		return prBodyInput{}, err
	}
	pull := object(event.get("pull_request"))
	if pull == nil {
		return prBodyInput{}, prConfigurationError("event has no pull_request object")
	}
	body, ok := pull.get("body").(string)
	if !ok {
		return prBodyInput{}, prConfigurationError("event pull_request.body must be a string")
	}
	login := pythonStr(object(pull.get("user")).get("login"))
	head := pythonStr(object(pull.get("head")).get("ref"))
	exempt := login == "dependabot[bot]" || login == "release-please[bot]" || login == "github-actions[bot]" && strings.HasPrefix(head, "release-please--branches--")
	repository := object(event.get("repository")).get("full_name")
	if !truth(repository) {
		repository = os.Getenv("GITHUB_REPOSITORY")
	}
	number := "unknown"
	if pull.has("number") {
		number = pythonStr(pull.get("number"))
	}
	return prBodyInput{body, pythonStr(repository), number, exempt}, nil
}

func validatePRBody(ctx context.Context, body string, lookup prIssueLookup, repository string) ([]Finding, error) {
	if !regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`).MatchString(repository) {
		return nil, prConfigurationError("repository must have owner/repository form")
	}
	cleaned := prStripIgnored(body)
	content := prReadContent(cleaned)
	findings := prSectionFindings(content)
	if len(content.summary) == 1 && !prMeaningful(content.summary[0], 3) {
		findings = append(findings, finding("substantive-summary", "The body must start with a summary that describes the change in non-placeholder prose.", ""))
	}
	issues, err := prTrackingFindings(ctx, cleaned, lookup)
	if err != nil {
		return nil, err
	}
	findings = append(findings, issues...)
	findings = append(findings, prClosingRoutes(cleaned, repository)...)
	if len(content.verification) == 1 && !prVerified(content.verification[0]) {
		findings = append(findings, finding("substantive-verification", "The test notes must record substantive commands and outcomes, or a reason a check was not run. Checklists and the list of changes are not evidence.", ""))
	}
	return findings, nil
}

func prSectionFindings(content prContent) []Finding {
	findings := []Finding{}
	for _, section := range []struct {
		heading  string
		contents []string
	}{{"Summary", content.summary}, {"Test Plan", content.verification}} {
		if len(section.contents) != 1 {
			findings = append(findings, finding("required-section", fmt.Sprintf("PR body must contain exactly one '## %s' section; found %d.", section.heading, len(section.contents)), ""))
		}
	}
	return findings
}

func prTrackingFindings(ctx context.Context, body string, lookup prIssueLookup) ([]Finding, error) {
	declarations := []prIssueReference{}
	for _, keyword := range []string{"Closes", "Refs"} {
		for _, number := range prIssueNumbers(body, keyword) {
			declarations = append(declarations, prIssueReference{keyword, number})
		}
	}
	reasons := prNoIssueReasons(body)
	if len(declarations) > 0 && len(reasons) > 0 {
		return []Finding{finding(issueTrackingRule, "The body must use either issue references or one 'No issue: ...' declaration, not both.", "")}, nil
	}
	if len(declarations) > 0 {
		return prVerifyDeclarations(ctx, declarations, lookup)
	}
	if len(reasons) != 1 || !prMeaningful(reasons[0], 2) {
		return []Finding{finding(issueTrackingRule, "The body needs open same-repository 'Closes #N' or 'Refs #N' lines or one substantive 'No issue: ...' declaration.", "")}, nil
	}
	return []Finding{}, nil
}

func prVerifyDeclarations(ctx context.Context, declarations []prIssueReference, lookup prIssueLookup) ([]Finding, error) {
	findings := []Finding{}
	for _, declaration := range declarations {
		failure, err := prInspectIssue(ctx, declaration, lookup)
		if err != nil {
			return nil, err
		}
		if failure != nil {
			findings = append(findings, *failure)
		}
	}
	return findings, nil
}

func prClosingRoutes(body, repository string) []Finding {
	findings := []Finding{}
	pattern := prClosingPattern()
	for _, line := range pythonLines(body, false) {
		if len(prIssueNumbers(line, "Closes")) > 0 {
			continue
		}
		for _, reference := range prClosingReferences(line, repository, pattern) {
			findings = append(findings, finding(issueTrackingRule, "'"+reference+"' is a GitHub closing reference; declare closure only as a standalone 'Closes #N' line, or reword the mention.", ""))
		}
	}
	return findings
}
