import { describe, expect, it } from 'vitest';
import {
  formatMoney,
  minorToAmountInput,
  parseMoneyInput,
  previewPercentLabel,
  safeVipColor,
  safeVipIcon,
  vipPlanName,
} from './payments';

describe('payment helpers', () => {
  it('parses and formats minor units without floating point drift', () => {
    expect(parseMoneyInput('12.34', 'CNY')).toBe(1234);
    expect(parseMoneyInput('1.2', 'CNY')).toBe(120);
    expect(parseMoneyInput('100', 'JPY')).toBe(100);
    expect(parseMoneyInput('1.234', 'CNY')).toBeNull();
    expect(parseMoneyInput('abc', 'CNY')).toBeNull();
    expect(minorToAmountInput(1234, 'CNY')).toBe('12.34');
    expect(minorToAmountInput(100, 'JPY')).toBe('100');
    expect(formatMoney(1234, 'CNY')).toContain('12.34');
  });

  it('rejects unsafe VIP presentation values', () => {
    expect(safeVipColor('#8b5cf6')).toBe('#8b5cf6');
    expect(safeVipColor('red; background: url(x)')).toBe('#8b5cf6');
    expect(safeVipIcon('sparkle')).toBe('sparkle');
    expect(safeVipIcon('Bad Icon')).toBe('sparkle');
    expect(vipPlanName({ names: { 'zh-CN': '会员', en: 'VIP' } })).toContain('会员');
  });

  it('describes the preview budget', () => {
    expect(previewPercentLabel(30)).toContain('30');
    expect(previewPercentLabel(200)).toContain('95');
  });
});
