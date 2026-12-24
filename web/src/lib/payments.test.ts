import { describe, expect, it } from 'vitest';
import {
  alipayScene,
  formatMoney,
  minorToAmountInput,
  parseMoneyInput,
  previewPercentLabel,
  safeVipColor,
  safeVipIcon,
  vipPlanName,
  vipPlansOf,
  weChatScene,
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

  it('picks the WeChat scene from the browser user agent', () => {
    expect(weChatScene('Mozilla/5.0 MicroMessenger/8.0')).toBe('jsapi');
    expect(weChatScene('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile')).toBe('h5');
    expect(weChatScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)')).toBe('native');
  });

  it('uses the configured WeChat payment method ahead of the browser user agent', () => {
    expect(weChatScene('Mozilla/5.0 MicroMessenger/8.0', 'native')).toBe('native');
    expect(weChatScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', 'jsapi')).toBe('jsapi');
    expect(weChatScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', 'h5')).toBe('h5');
  });

  it('routes across multiple added WeChat payment methods', () => {
    const all = ['jsapi', 'h5', 'native'] as const;
    expect(weChatScene('Mozilla/5.0 MicroMessenger/8.0', all)).toBe('jsapi');
    expect(weChatScene('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile', all)).toBe('h5');
    expect(weChatScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', all)).toBe('native');
    expect(weChatScene('Mozilla/5.0 MicroMessenger/8.0', ['h5', 'native'])).toBe('native');
    expect(weChatScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', ['h5'])).toBe('h5');
    expect(weChatScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', [])).toBe('native');
  });

  it('routes across the four official Alipay products', () => {
    const all = ['jsapi', 'wap', 'page', 'face'] as const;
    expect(alipayScene('Mozilla/5.0 MicroMessenger/8.0 AlipayClient/10.5', all)).toBe('jsapi');
    expect(alipayScene('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile', all)).toBe('wap');
    expect(alipayScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', all)).toBe('page');
    expect(alipayScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', ['face'])).toBe('face');
    expect(alipayScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', ['jsapi', 'wap'])).toBe('wap');
    expect(alipayScene('Mozilla/5.0 (Windows NT 10.0; Win64; x64)', [])).toBe('page');
  });

  it('prefers vip_plans and falls back to the legacy vip field', () => {
    expect(vipPlansOf({ vip_plans: [{ id: 'a' }, { id: 'b' }] as never }).map((p) => p.id)).toEqual(['a', 'b']);
    expect(vipPlansOf({ vip: { id: 'legacy' } as never }).map((p) => p.id)).toEqual(['legacy']);
  });
});
