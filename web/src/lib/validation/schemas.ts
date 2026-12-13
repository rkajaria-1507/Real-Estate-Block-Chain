import { z } from 'zod';

const trimmed = (max: number, label: string) =>
  z.string().trim().max(max, `${label} must be at most ${max} characters.`);
const required = (max: number, label: string) => trimmed(max, label).min(1, `Enter ${label.toLowerCase()}.`);
const optional = (max: number, label: string) =>
  trimmed(max, label)
    .optional()
    .transform((v) => (v ? v : undefined));

export const emailSchema = z
  .string()
  .trim()
  .toLowerCase()
  .pipe(z.email('Enter an email address like name@firm.in.'));

export const signInSchema = z.object({
  email: emailSchema,
  password: z.string().min(1, 'Enter your password.'),
});

export const magicLinkSchema = z.object({ email: emailSchema });

export const passwordSchema = z
  .string()
  .min(12, 'Use at least 12 characters.')
  .max(128, 'Use at most 128 characters.')
  .refine((v) => /[a-zA-Z]/.test(v) && /[^a-zA-Z]/.test(v), 'Mix letters with numbers or symbols.');

export const newPasswordSchema = z
  .object({ password: passwordSchema, confirm: z.string() })
  .refine((v) => v.password === v.confirm, { path: ['confirm'], message: 'The two passwords do not match.' });

export const mfaCodeSchema = z.object({
  code: z
    .string()
    .trim()
    .regex(/^\d{6}$/, 'Enter the 6-digit code from your authenticator app.'),
});

export const accessSegments = [
  'law_firm',
  'lender',
  'broker',
  'developer',
  'government',
  'individual',
  'other',
] as const;

export const accessRequestSchema = z.object({
  name: required(200, 'Your name'),
  email: emailSchema,
  organisation: required(200, 'Organisation'),
  segment: z.enum(accessSegments, 'Choose what describes you best.'),
  message: optional(2000, 'Message'),
  website: z.string().max(200).optional(),
});

export const joinSchema = z.object({
  token: z.string().regex(/^[A-Za-z0-9_-]{43}$/, 'This invitation link is not complete.'),
  displayName: required(200, 'Your name'),
});

export const createAccountSchema = z
  .object({ email: emailSchema, password: passwordSchema, confirm: z.string() })
  .refine((v) => v.password === v.confirm, { path: ['confirm'], message: 'The two passwords do not match.' });

export const propertySchema = z
  .object({
    kind: z.enum(['flat', 'plot', 'independent_house'], 'Choose the kind of property.'),
    label: required(200, 'A name for this property'),
    address: optional(500, 'Address'),
    localityId: z.uuid('Choose the ward or mouza.'),
    identifierScheme: optional(100, 'Identifier type'),
    identifierValue: optional(100, 'Identifier'),
  })
  .refine((v) => !v.identifierValue || v.identifierScheme, {
    path: ['identifierScheme'],
    message: 'Say which register this number comes from.',
  });

export const searchRequestSchema = z
  .object({
    propertyId: z
      .string()
      .optional()
      .transform((v) => (v ? v : undefined))
      .pipe(z.uuid().optional()),
    addressText: optional(1000, 'Address'),
    landDetails: optional(2000, 'Land details'),
    priority: z.enum(['standard', 'express']).default('standard'),
  })
  .refine((v) => v.propertyId || v.addressText || v.landDetails, {
    path: ['addressText'],
    message: 'Choose a property, or describe the address or land details.',
  });

export const roles = [
  'customer_admin',
  'customer_member',
  'platform_admin',
  'platform_reviewer',
  'platform_sourcer',
] as const;

export const invitationSchema = z.object({
  email: emailSchema,
  role: z.enum(roles, 'Choose a role.'),
});

export const organisationSchema = z.object({
  kind: z.enum(['lender', 'law_firm', 'broker', 'government', 'developer', 'individual'], 'Choose a kind.'),
  legalName: required(200, 'Legal name'),
  shortCode: z
    .string()
    .trim()
    .toUpperCase()
    .optional()
    .transform((v) => (v ? v : undefined))
    .pipe(
      z
        .string()
        .regex(/^[A-Z0-9_]{2,20}$/, 'Use 2–20 capital letters, digits or underscores.')
        .optional(),
    ),
  adminEmail: z
    .string()
    .trim()
    .toLowerCase()
    .optional()
    .transform((v) => (v ? v : undefined))
    .pipe(z.email('Enter an email address like name@firm.in.').optional()),
});

export const decisionFileSchema = z.object({
  fileId: z.uuid(),
  title: required(200, 'Title'),
  sourceRecordRef: optional(200, 'Source reference'),
  recordAsOf: z.iso.date('Enter the date the record shows.'),
});

export const reviewDecisionSchema = z.discriminatedUnion('outcome', [
  z.object({
    outcome: z.literal('accept'),
    files: z.array(decisionFileSchema).min(1),
    reason: optional(2000, 'Note'),
  }),
  z.object({ outcome: z.literal('reject'), reason: required(2000, 'A reason') }),
  z.object({ outcome: z.literal('needs_info'), reason: required(2000, 'What you need') }),
]);

export const sourcingStartSchema = z.object({
  propertyId: z.uuid('Choose the property this request is about.'),
  route: z.enum(
    ['rti', 'certified_copy', 'customer_obtained', 'public_portal_by_customer'],
    'Choose a route.',
  ),
});

export const sourcingCloseSchema = z
  .object({
    outcome: z.enum(['fulfilled', 'not_found']),
    note: optional(2000, 'Note'),
    sourcingCostRupees: z
      .string()
      .optional()
      .transform((v) => (v ? Number(v) : undefined))
      .pipe(z.number().min(0, 'Cost cannot be negative.').optional()),
  })
  .refine((v) => v.outcome !== 'not_found' || v.note, {
    path: ['note'],
    message: 'Say where you searched and as of when.',
  });

export const sourcedDocumentSchema = z.object({
  uploadId: z.uuid('Upload the file first.'),
  sourceSystem: required(100, 'Source'),
  title: required(200, 'Title'),
  retrievalMethod: z.enum(['certified_copy', 'rti', 'public_portal_by_customer', 'api']),
  sourceRecordRef: optional(200, 'Source reference'),
  recordAsOf: z.iso.date('Enter the date the record shows.'),
  searchRequestId: z
    .string()
    .optional()
    .transform((v) => (v ? v : undefined))
    .pipe(z.uuid().optional()),
});

export const triageSchema = z.object({
  status: z.enum(['contacted', 'invited', 'declined', 'spam']),
  note: optional(2000, 'Note'),
});

export const profileSchema = z.object({ displayName: required(200, 'Your name') });

/** Field errors from a failed parse, first message per field. */
export function fieldErrors(error: z.ZodError): Record<string, string> {
  const flat = z.flattenError(error);
  const out: Record<string, string> = {};
  for (const [k, msgs] of Object.entries(flat.fieldErrors) as [string, string[] | undefined][]) {
    if (msgs?.[0]) out[k] = msgs[0];
  }
  if (flat.formErrors[0]) out._form = flat.formErrors[0];
  return out;
}

/** FormData to a plain object (last value wins; empty strings kept for Zod to judge). */
export function formToObject(fd: FormData): Record<string, string> {
  const o: Record<string, string> = {};
  for (const [k, v] of fd.entries()) if (typeof v === 'string' && !k.startsWith('$ACTION')) o[k] = v;
  return o;
}
