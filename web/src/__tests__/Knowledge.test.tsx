import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';

// mock api（Knowledge 页：库列表 + 文档列表 + 检索试测）
vi.mock('../api', () => ({
  api: {
    listKBs: vi.fn().mockResolvedValue({
      items: [{ id: 5, name: '运维手册', description: '发布 SOP', doc_count: 2, created_at: '2026-12-03T00:00:00Z' }],
      total: 1,
    }),
    listKBDocs: vi.fn().mockResolvedValue({
      items: [{ id: 7, kb_id: 5, name: '发布流程', chunks: 3, created_at: '2026-12-03T00:00:00Z' }],
      total: 1,
    }),
    searchKB: vi.fn().mockResolvedValue({
      items: [{ id: 1, doc_id: 7, kb_id: 5, seq: 1, content: '发布前检查 staging 只读副本', doc_name: '发布流程', score: 30 }],
      total: 1,
    }),
  },
}));

const Knowledge = () => import('../pages/Knowledge').then((m) => m.default);

const renderPage = async () => {
  const Comp = await Knowledge();
  return render(
    <MemoryRouter>
      <Comp />
    </MemoryRouter>,
  );
};

const waitForText = async (container: HTMLElement, text: string) => {
  for (let i = 0; i < 20; i++) {
    await new Promise((r) => setTimeout(r, 50));
    if ((container.textContent ?? '').includes(text)) return true;
  }
  return false;
};

describe('Knowledge 页渲染（K 系列）', () => {
  it('库行条渲染：库名/文档数/描述', async () => {
    const { container } = await renderPage();
    expect(await waitForText(container, '运维手册')).toBe(true);
    expect(container.textContent).toContain('2 文档');
    expect(container.textContent).toContain('发布 SOP');
  }, 3000);

  it('选中库展开文档区：分段数可见（列表聚合口径）', async () => {
    const { container } = await renderPage();
    await waitForText(container, '运维手册');
    fireEvent.click(screen.getByText('运维手册'));
    expect(await waitForText(container, '发布流程')).toBe(true);
    expect(container.textContent).toContain('3 段');
    expect(container.textContent).toContain('添加文档'); // 加文档表单出现
  }, 3000);

  it('检索试测命中：doc 名/seq/计分/内容展示', async () => {
    const { container } = await renderPage();
    await waitForText(container, '检索试测');
    const q = screen.getByPlaceholderText(/在「运维手册」中检索|跨全部库检索/) as HTMLInputElement;
    fireEvent.change(q, { target: { value: '发布检查' } });
    fireEvent.keyDown(q, { key: 'Enter' });
    expect(await waitForText(container, '30 分')).toBe(true);
    expect(container.textContent).toContain('发布前检查 staging 只读副本');
    expect(container.textContent).toContain('seq 1');
  }, 3000);
});
