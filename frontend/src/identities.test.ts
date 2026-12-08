import { describe, expect, it } from 'vitest'
import {
  resolveActor,
  resolveConversation,
  resolveEventActor,
  resolveEventConversation,
  shortIdentityId,
} from './identities'
import { recentActors, recentConversations } from './picks'
import type { HubEvent, IdentityLabel } from './types'

const qqEvent: HubEvent = {
  id: 'e1',
  source: 'qq-1',
  plugin: 'qqbot',
  type: 'message.created',
  time: '2026-12-08T17:20:00+08:00',
  conversation: { id: 'user:313ADCE60AD688FBEF1996A97B2BCD7D', kind: 'private' },
  actor: { id: '313ADCE60AD688FBEF1996A97B2BCD7D' },
  payload: { text: '测试一下机器人通知' },
}

const qqGroupEvent: HubEvent = {
  id: 'e2',
  source: 'qq-1',
  plugin: 'qqbot',
  type: 'message.created',
  time: '2026-12-08T17:21:00+08:00',
  conversation: { id: 'group:99887766554433221100AABBCCDDEEFF', kind: 'group' },
  actor: { id: '313ADCE60AD688FBEF1996A97B2BCD7D' },
  payload: { text: '群里发一条' },
}

describe('shortIdentityId', () => {
  it('shortens long prefixed openids while preserving prefix and ends', () => {
    expect(shortIdentityId('user:313ADCE60AD688FBEF1996A97B2BCD7D')).toBe('user:313ADCE6…BCD7D')
    expect(shortIdentityId('group:99887766554433221100AABBCCDDEEFF')).toBe('group:99887766…DEEFF')
  })

  it('keeps short ids, emails, and repo refs untouched', () => {
    expect(shortIdentityId('123456789')).toBe('123456789')
    expect(shortIdentityId('someone.very.long@example.com')).toBe('someone.very.long@example.com')
    expect(shortIdentityId('organization-name/repository-name#123')).toBe('organization-name/repository-name#123')
  })
})

describe('identity resolution', () => {
  it('provides message context and short id when unnamed', () => {
    const conv = resolveConversation('qq-1', qqEvent.conversation!.id, [], [qqEvent])
    expect(conv.named).toBe(false)
    expect(conv.display).toBe('user:313ADCE6…BCD7D')
    expect(conv.kindText).toBe('私聊')
    expect(conv.lastText).toBe('测试一下机器人通知')
  })

  it('inherits custom label between private conversation and actor', () => {
    const convLabel: IdentityLabel[] = [
      { source: 'qq-1', kind: 'conversation', id: qqEvent.conversation!.id, name: '我的 QQ' },
    ]
    const actor = resolveEventActor(qqEvent, convLabel)
    expect(actor?.display).toBe('我的 QQ')
    expect(actor?.directCustom).toBe('')
    expect(actor?.custom).toBe('我的 QQ')

    const actorLabel: IdentityLabel[] = [{ source: 'qq-1', kind: 'actor', id: qqEvent.actor!.id, name: '小明' }]
    const conv = resolveEventConversation(qqEvent, actorLabel)
    expect(conv?.display).toBe('小明')
    expect(conv?.custom).toBe('小明')

    const group = resolveEventConversation(qqGroupEvent, actorLabel)
    expect(group?.named).toBe(false)

    const actorFromEvents = resolveActor('qq-1', qqEvent.actor!.id, convLabel, [qqGroupEvent, qqEvent])
    expect(actorFromEvents.display).toBe('我的 QQ')
  })
})

describe('picks', () => {
  it('shows recent message context, kind badge, and saved labels outside recent events', () => {
    const labels: IdentityLabel[] = [
      { source: 'qq-1', kind: 'conversation', id: qqEvent.conversation!.id, name: '我的 QQ' },
      { source: 'qq-1', kind: 'conversation', id: 'group:OLDGROUP12345678901234567890', name: '运维告警群' },
    ]
    const groups = recentConversations([qqGroupEvent, qqEvent], 'qq-1', labels)
    expect(groups).toHaveLength(2)
    expect(groups[0].title).toBe('最近有消息的会话')
    expect(groups[0].items).toHaveLength(2)

    const groupItem = groups[0].items[0]
    expect(groupItem.label).toBe('group:99887766…DEEFF')
    expect(groupItem.mono).toBe(true)
    expect(groupItem.badge).toBe('群聊')
    expect(groupItem.detail).toContain('群里发一条')
    expect(groupItem.editable?.current).toBe('')

    const privateItem = groups[0].items[1]
    expect(privateItem.label).toBe('我的 QQ')
    expect(privateItem.mono).toBe(false)
    expect(privateItem.badge).toBe('私聊')
    expect(privateItem.sample).toBe('user:313ADCE6…BCD7D')
    expect(privateItem.detail).toContain('测试一下机器人通知')
    expect(privateItem.editable?.current).toBe('我的 QQ')

    expect(groups[1].title).toBe('已备注的会话')
    expect(groups[1].items).toHaveLength(1)
    expect(groups[1].items[0].label).toBe('运维告警群')
  })

  it('includes saved actor labels and message context in recentActors', () => {
    const labels: IdentityLabel[] = [{ source: 'qq-1', kind: 'actor', id: 'OLDACTOR', name: '老王' }]
    const groups = recentActors([qqEvent], labels, ['qq-1'])
    expect(groups).toHaveLength(2)
    expect(groups[0].items[0].detail).toContain('测试一下机器人通知')
    expect(groups[1].title).toBe('已备注的发送者')
    expect(groups[1].items[0].label).toBe('老王')
  })
})
