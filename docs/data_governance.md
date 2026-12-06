# Data governance and intelligence-use controls

**Status:** Governance framework requiring approval by the accountable data
controller, privacy/legal function, security owner and operational owners.
This document is not a legal opinion, does not establish a lawful basis, and
does not authorise a new collection or sharing purpose.

## 1. Governance ownership

Before any deployment processes operational data, appoint and record:
- the data controller / accountable public authority and each joint controller,
  where applicable;
- a data protection / privacy lead and legal reviewer;
- a data owner for each source system and data domain;
- a security classification owner and key custodian;
- an operational owner for each intelligence capability;
- an independent reviewer for complaints, access recertification and
  consequential decisions.

Record the accountable role, escalation contact, approval date and review
date in the controlled governance register. Do not use a software role as a
substitute for a named accountable owner.

## 2. Source register and purpose limitation

Every data source must have a register entry before ingestion. The entry must
identify:
- source owner, system, collection method, provenance and integrity controls;
- the specific operational purpose and permitted decision context;
- the applicable legal basis and jurisdiction, confirmed by qualified counsel;
- data subjects, affected communities and likely consequences;
- classification, accuracy limitations, coverage and known bias;
- fields collected, fields excluded, frequency and retention trigger;
- permitted recipients, cross-border transfers and onward-sharing conditions;
- data quality owner, correction route and deletion / legal-hold process.

Do not infer that a source is lawful or sufficiently accurate merely because
it is technically accessible, public, supplied by a partner or already present
in the database. Do not introduce external intelligence feeds, scraped data,
brokered identity data or location feeds without separate approval and a
documented necessity assessment.

## 3. Data minimisation and classification

Use the minimum fields needed for the stated purpose. Separate identity,
contact details, precise location, narrative, media, corroboration metadata,
mission records and aggregate analytics. Do not copy raw reports or
identifiers into aggregate capability responses.

Each field and dataset must have a classification and handling label. Define
approved storage, encryption, key custody, export, printing, transmission and
declassification rules for each label. Apply least privilege at the field,
record, tenant and service boundary where the platform supports it. Access
must be based on a recorded role, clearance, operational purpose and need to
know; role possession alone is insufficient.

The intelligence capability API currently returns aggregate indicators,
not individual identities or raw report content. That is a code-level
minimisation control, not a substitute for source-system access controls or
a complete privacy impact assessment.

## 4. Retention, deletion and legal holds

The organisation must approve a retention schedule for each data category.
Do not invent a single universal retention period. The schedule must define:
- the business / legal purpose and retention trigger;
- the approved period and accountable approver;
- archival and access restrictions;
- deletion method and evidence of deletion;
- legal-hold and investigation exceptions;
- treatment of backups, caches, exports, replicas and derived data;
- how deletion propagates to partner deployments.

Until a schedule is approved, do not claim compliance with retention or
erasure obligations. A production launch must have a documented owner and
workflow for data-subject or affected-person requests, correction,
restriction, deletion and appeal, subject to legally approved exceptions.

## 5. Partner and cross-border exchange

Before an agency or national partner is activated, execute and register an
approved data-sharing instrument. Define:
- permitted data categories and classification ceilings;
- purpose, legal authority, recipient and user groups;
- data minimisation and pseudonymisation expectations;
- source provenance, confidence and uncertainty markers;
- signature, encryption, key rotation and partner revocation;
- retention, onward sharing, breach notification and audit rights;
- cross-border transfer assessment and applicable safeguards;
- correction, dispute resolution and termination procedures.

The exchange-health summary in NCIX does not authorise data sharing. Partner
trust, signature validity and a successful transport connection are not proof
that a particular disclosure is lawful or proportionate.

## 6. Intelligence, automated analysis and human review

All eight capability modules are aggregate decision-support functions. They
must not be treated as adjudication, evidence of guilt, proof of threat,
independent verification or a substitute for accountable professional
judgement.

Additional rules:
- NIFE clusters incident reports; it must not identify an actor or infer
  coordination from co-location alone.
- NEPR trend deviations must not be presented as a prediction or as proof that
  an area is unsafe.
- NSAE aggregates stored alert fields and must disclose sample and coverage
  limits.
- IACN is a coordination overview; it must not initiate or authorise dispatch.
- NEWRE is review-only; a separate authorised person must validate information
  before any public warning or response action.
- TVE corroboration metrics do not establish truth; coercion-flagged reports
  must be excluded and sources assessed independently.
- NCIX reports transport / exchange health; it must not expose another
  deployment's records without explicit sharing authority.
- SDGA must retain coarse aggregation and suppression; no person-level
  tracking or reconstruction of individual movement is permitted through
  this API.

No capability may automatically detain, target, arrest, classify a person as
a threat, deny a service, dispatch force or publish a public accusation.
Any future use that could materially affect rights, safety or liberty requires
a separate impact assessment, legal approval, documented necessity and
proportionality, an effective human review / override path and independent
oversight before implementation.

## 7. Quality, bias and contestability

For each source and capability, measure and publish internally:
- completeness, timeliness, provenance and independently checked accuracy;
- geographic and population coverage, including under-represented areas;
- false-positive and false-negative rates where labels permit;
- calibration, drift and sensitivity to missing or adversarial inputs;
- how thresholds affect different communities and operational teams;
- reviewer override rates, reasons, appeals and correction outcomes.

A result with insufficient evidence must be labelled `INSUFFICIENT_DATA`.
Do not convert missing data into a low-risk classification. Preserve uncertainty
and source disagreement. Provide a correction/appeal channel for people
materially affected by data used in a consequential decision.

## 8. Security, audit and accountability

Require authenticated service identities, least-privilege database accounts,
short-lived managed credentials, TLS, encryption at rest, key rotation,
segregated signing keys and auditable access. Protect audit and evidence
records from unauthorised change, and test the complete verification path.
Historical unsigned records must remain explicitly unverified.

Log access, export, disclosure, policy change, model/configuration change,
override and deletion events with actor, purpose, time, source and outcome.
Do not log raw secrets or unnecessary personal information. Restrict audit
log access, retain it under an approved schedule, and provide independent
review of privileged access.

## 9. Incident response and assurance

Maintain tested procedures for suspected unlawful access, data loss,
misclassification, partner disclosure, coercion, model drift and erroneous
public warnings. Preserve evidence, limit further processing, notify the
accountable privacy/legal/security owners and follow approved notification
rules. Test key revocation, partner suspension and session invalidation.

Before production approval, retain:
- approved data inventory and purpose register;
- legal / privacy impact assessment and sharing instruments;
- role / clearance matrix and access recertification record;
- retention/deletion schedule and legal-hold process;
- security assessment and incident-response exercise;
- capability evaluation reports and reviewer training;
- signed change approvals and release evidence.

## 10. Review cadence and change control

The accountable governance board must set a review cadence and review after
any material source, purpose, model, geography, partner, retention or decision
change. A capability cannot silently expand its purposes, granularity,
recipient list or authority through a software release.
