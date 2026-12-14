import { describe, expect, it } from 'vitest';
import {
  accessRequestSchema,
  fieldErrors,
  joinSchema,
  newPasswordSchema,
  propertySchema,
  reviewDecisionSchema,
  searchRequestSchema,
  sourcingCloseSchema,
} from './schemas';

const uuid = '01a26f47-3845-7271-abf1-692bb03f739f';

describe('accessRequestSchema', () => {
  it('normalises email and drops an empty message', () => {
    const r = accessRequestSchema.parse({
      name: ' Asha ',
      email: ' Asha@Firm.IN ',
      organisation: 'Firm',
      segment: 'law_firm',
      message: '',
    });
    expect(r).toMatchObject({ name: 'Asha', email: 'asha@firm.in', message: undefined });
  });
  it('explains a bad email', () => {
    const r = accessRequestSchema.safeParse({
      name: 'A',
      email: 'nope',
      organisation: 'F',
      segment: 'lender',
    });
    expect(r.success).toBe(false);
    if (!r.success) expect(fieldErrors(r.error).email).toMatch(/email address/);
  });
});

describe('newPasswordSchema', () => {
  it('needs 12+ characters, mixed, and a match', () => {
    expect(newPasswordSchema.safeParse({ password: 'short1', confirm: 'short1' }).success).toBe(false);
    expect(
      newPasswordSchema.safeParse({ password: 'onlyletterslong', confirm: 'onlyletterslong' }).success,
    ).toBe(false);
    const r = newPasswordSchema.safeParse({ password: 'kolkata-2026-deed', confirm: 'kolkata-2026-deeds' });
    expect(r.success).toBe(false);
    if (!r.success) expect(fieldErrors(r.error).confirm).toMatch(/do not match/);
    expect(
      newPasswordSchema.safeParse({ password: 'kolkata-2026-deed', confirm: 'kolkata-2026-deed' }).success,
    ).toBe(true);
  });
});

describe('propertySchema', () => {
  it('requires a scheme when a number is given', () => {
    const r = propertySchema.safeParse({
      kind: 'plot',
      label: 'Plot',
      localityId: uuid,
      identifierValue: '9999',
    });
    expect(r.success).toBe(false);
    if (!r.success) expect(fieldErrors(r.error).identifierScheme).toBeDefined();
  });
  it('accepts Bengali digits in the identifier', () => {
    expect(
      propertySchema.safeParse({
        kind: 'plot',
        label: 'Plot',
        localityId: uuid,
        identifierScheme: 'wb_lr_dag',
        identifierValue: '৯৯৯৯',
      }).success,
    ).toBe(true);
  });
});

describe('searchRequestSchema', () => {
  it('needs a property or a description', () => {
    expect(searchRequestSchema.safeParse({ priority: 'standard' }).success).toBe(false);
    expect(searchRequestSchema.safeParse({ addressText: '12 Lake Road', priority: 'express' }).success).toBe(
      true,
    );
    expect(searchRequestSchema.safeParse({ propertyId: uuid }).data?.priority).toBe('standard');
  });
});

describe('reviewDecisionSchema', () => {
  it('accept needs a dated title per file', () => {
    expect(reviewDecisionSchema.safeParse({ outcome: 'accept', files: [] }).success).toBe(false);
    expect(
      reviewDecisionSchema.safeParse({
        outcome: 'accept',
        files: [{ fileId: uuid, title: 'Deed', recordAsOf: '2019-06-14' }],
      }).success,
    ).toBe(true);
    expect(
      reviewDecisionSchema.safeParse({
        outcome: 'accept',
        files: [{ fileId: uuid, title: 'Deed', recordAsOf: '14/06/2019' }],
      }).success,
    ).toBe(false);
  });
  it('reject needs a reason', () => {
    expect(reviewDecisionSchema.safeParse({ outcome: 'reject', reason: '' }).success).toBe(false);
  });
});

describe('sourcingCloseSchema', () => {
  it('not found needs a note; cost becomes a number', () => {
    expect(sourcingCloseSchema.safeParse({ outcome: 'not_found' }).success).toBe(false);
    expect(
      sourcingCloseSchema.parse({ outcome: 'fulfilled', sourcingCostRupees: '1500' }).sourcingCostRupees,
    ).toBe(1500);
  });
});

describe('joinSchema', () => {
  it('checks the token shape', () => {
    expect(joinSchema.safeParse({ token: 'short', displayName: 'A' }).success).toBe(false);
    expect(joinSchema.safeParse({ token: 'a'.repeat(43), displayName: 'A' }).success).toBe(true);
  });
});
