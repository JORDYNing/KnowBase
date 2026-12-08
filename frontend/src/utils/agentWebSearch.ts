import type { WebSearchProviderEntity } from '@/api/web-search-provider';
import type { WebSearchResultItem } from '../types/tool-results';
import type { KnowledgeReferenceLike } from './referenceSources';

export type AgentWebSearchConfig = {
  web_search_enabled?: boolean;
  web_search_provider_id?: string;
};

/** 解析智能体实际会使用的搜索引擎 ID（与后端 agent > tenant default 逻辑一致） */
export function resolveAgentWebSearchProviderId(
  config: AgentWebSearchConfig | undefined,
  providers: WebSearchProviderEntity[],
): string | null {
  const explicitId = config?.web_search_provider_id?.trim();
  if (explicitId) {
    return providers.some((p) => p.id === explicitId) ? explicitId : null;
  }
  const defaultProvider = providers.find((p) => p.is_default);
  return defaultProvider?.id ?? null;
}

export function isAgentWebSearchEnabled(config: AgentWebSearchConfig | undefined): boolean {
  return config?.web_search_enabled === true;
}

/** 智能体已启用网络搜索，且能解析到可用搜索引擎 */
export function isAgentWebSearchReady(
  config: AgentWebSearchConfig | undefined,
  providers: WebSearchProviderEntity[],
): boolean {
  if (!isAgentWebSearchEnabled(config)) return false;
  return resolveAgentWebSearchProviderId(config, providers) !== null;
}

/** 空间级默认搜索引擎是否可用（无智能体约束时） */
export function isTenantWebSearchReady(providers: WebSearchProviderEntity[]): boolean {
  return providers.some((p) => p.is_default);
}

/** Search tools share result rendering, citations and history handling. */
export function isWebSearchResultTool(toolName: string | null | undefined): boolean {
  return toolName === 'web_search' || toolName === 'youtube_search' || toolName === 'steamdb_search';
}

export function youtubeSearchUnavailableReason(
  config: AgentWebSearchConfig | undefined,
  providers: WebSearchProviderEntity[],
): 'youtubeSearch.requiresWebSearch' | 'youtubeSearch.requiresProvider' | undefined {
  if (!isAgentWebSearchEnabled(config)) return 'youtubeSearch.requiresWebSearch';
  if (!resolveAgentWebSearchProviderId(config, providers)) return 'youtubeSearch.requiresProvider';
  return undefined;
}

/** SteamDB uses the agent's existing web search provider and runtime switch. */
export function steamdbSearchUnavailableReason(
  config: AgentWebSearchConfig | undefined,
  providers: WebSearchProviderEntity[],
): 'steamdbSearch.requiresWebSearch' | 'steamdbSearch.requiresProvider' | undefined {
  if (!isAgentWebSearchEnabled(config)) return 'steamdbSearch.requiresWebSearch';
  if (!resolveAgentWebSearchProviderId(config, providers)) return 'steamdbSearch.requiresProvider';
  return undefined;
}

/** Preserve each provider excerpt's own source and date across stream/history. */
export function buildWebSearchReferences(results: WebSearchResultItem[]): KnowledgeReferenceLike[] {
  return results.filter((item) => item?.url).map((item, index) => {
    const multiple = (item.provider_results?.length ?? 0) > 1;
    const content = multiple
      ? item.provider_results!.map((hit, hitIndex) => [
        `[${hitIndex + 1}] ${[hit.source, hit.published_at, hit.age].filter(Boolean).join(' · ')}`,
        hit.title,
        ...new Set([hit.snippet, hit.content].filter(Boolean)),
      ].filter(Boolean).join('\n\n')).join('\n\n')
      : [...new Set([item.snippet, item.content].filter(Boolean))].join('\n\n');
    return {
      id: item.url,
      chunk_type: 'web_search',
      knowledge_title: item.title || item.source || item.url,
      content,
      metadata: {
        url: item.url,
        title: item.title || '',
        // A merged row's first date/source does not describe every excerpt.
        ...(!multiple ? {
          snippet: item.snippet || item.content || '',
          ...(item.source ? { source: item.source } : {}),
          ...(item.age ? { age: item.age } : {}),
          ...(item.published_at ? { published_at: item.published_at } : {}),
        } : {}),
        ...(item.provider_results ? { provider_results: JSON.stringify(item.provider_results) } : {}),
        ...(item.full_output_path ? { full_output_path: item.full_output_path } : {}),
      },
      chunk_index: item.result_index ?? index + 1,
    };
  });
}
