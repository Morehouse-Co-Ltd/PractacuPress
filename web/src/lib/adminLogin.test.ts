import { describe, expect, it } from 'vitest';
import { isAdminLoginRoute } from './adminLogin';

describe('后台登录界面识别', () => {
  it('指向默认后台入口或其子路径的登录页算后台登录', () => {
    expect(isAdminLoginRoute('/login', '?next=%2Fadmin', {})).toBe(true);
    expect(isAdminLoginRoute('/login', '?next=%2Fadmin%2Fsettings', {})).toBe(true);
    expect(isAdminLoginRoute('/login/', '?next=%2Fadmin%3Ftab%3D1', {})).toBe(true);
  });

  it('自定义后台入口也识别', () => {
    expect(
      isAdminLoginRoute('/login', '?next=%2Fmanage%2Fusers', { admin_path: '/manage' }),
    ).toBe(true);
  });

  it('读者普通登录、注册与其它页面不算后台登录', () => {
    expect(isAdminLoginRoute('/login', '', {})).toBe(false);
    expect(isAdminLoginRoute('/login', '?next=%2Farticles%2F1', {})).toBe(false);
    expect(isAdminLoginRoute('/login', '?next=%2Fadministrator', {})).toBe(false);
    expect(isAdminLoginRoute('/login', '?next=https%3A%2F%2Fevil.test%2Fadmin', {})).toBe(false);
    expect(isAdminLoginRoute('/register', '?next=%2Fadmin', {})).toBe(false);
    expect(isAdminLoginRoute('/setup', '', {})).toBe(false);
  });

  it('个人博客的登录页本身就是管理员入口', () => {
    expect(isAdminLoginRoute('/login', '', { site_kind: 'personal' })).toBe(true);
    expect(isAdminLoginRoute('/register', '', { site_kind: 'personal' })).toBe(false);
  });
});