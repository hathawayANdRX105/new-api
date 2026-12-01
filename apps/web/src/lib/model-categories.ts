/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

type ModelCategoryRule = {
  name: string
  keywords?: readonly string[]
  pattern?: RegExp
  /**
   * Display icon (@lobehub/icons key) for this vendor. Kept next to the rule
   * so introducing a category forces an icon decision; `model-icon.ts` builds
   * its lookup from these rules instead of restating the category list.
   */
  icon?: string
}

// Rules are ordered so platform-specific IDs such as Perplexity's Sonar and
// NVIDIA's Nemotron take precedence over the base Llama/Mixtral family name.
const MODEL_CATEGORY_RULES: readonly ModelCategoryRule[] = [
  { name: 'Perplexity', icon: 'Perplexity', keywords: ['perplexity', 'sonar-'] },
  { name: 'NVIDIA', icon: 'Nvidia.Color', keywords: ['nvidia/', 'nvidia.', 'nemotron'] },
  {
    name: 'OpenAI',
    icon: 'OpenAI',
    keywords: [
      'openai/',
      'openai.',
      'gpt-',
      'chatgpt-',
      'codex-',
      'dall-e-',
      'whisper-',
      'omni-moderation-',
      'text-moderation-',
      'text-embedding-ada-',
      'text-embedding-3-',
      'text-ada-',
      'text-babbage-',
      'text-curie-',
      'davinci-',
      'babbage-',
      'computer-use-preview',
      'sora',
    ],
    pattern: /(?:^|[/.:])(?:o(?:1|3|4)(?=$|[-.:])|tts-)/,
  },
  { name: 'Anthropic', icon: 'Claude.Color', keywords: ['anthropic', 'claude'] },
  {
    name: 'Gemini',
    icon: 'Gemini.Color',
    keywords: [
      'gemini',
      'gemma',
      'learnlm',
      'imagen',
      'veo',
      'nano-banana',
      'palm-',
    ],
    pattern: /(?:^|[/.:])aqa$/,
  },
  { name: 'xAI', icon: 'XAI', keywords: ['x-ai/', 'xai/', 'xai-', 'grok'] },
  { name: 'DeepSeek', icon: 'DeepSeek.Color', keywords: ['deepseek'] },
  {
    name: 'Qwen',
    icon: 'Qwen.Color',
    keywords: ['qwen', 'qwq-', 'qvq-', 'tongyi', 'gte-'],
    pattern: /(?:^|[/.:])(?:text-embedding-v\d+|gui-plus|z-image)(?:$|[-_.:])/,
  },
  { name: 'Wan', pattern: /(?:^|[/.:])wan(?:x?\d|[-_])/ },
  { name: 'Moonshot', icon: 'Moonshot', keywords: ['moonshot', 'kimi-'] },
  {
    name: 'MiniMax',
    icon: 'Minimax.Color',
    keywords: ['minimax', 'abab', 'hailuo'],
    pattern: /^(?:t2v|i2v|s2v)-01(?:-|$)/,
  },
  {
    name: 'Doubao',
    icon: 'Doubao.Color',
    keywords: ['doubao', 'volcengine', 'seedance', 'seedream', 'seed-1-'],
  },
  {
    name: 'Zhipu',
    icon: 'Zhipu.Color',
    keywords: ['zhipu', 'zai-org', 'thudm', 'chatglm', 'cogview', 'cogvideo'],
    pattern: /(?:^|[/._-])glm(?=$|[-._])/,
  },
  { name: 'Baidu', icon: 'Wenxin.Color', keywords: ['baidu', 'wenxin', 'ernie'] },
  { name: 'Yi', icon: 'Yi.Color', keywords: ['01-ai/'], pattern: /(?:^|[/.:])yi(?=$|[-_])/ },
  { name: 'iFlytek', icon: 'Spark.Color', keywords: ['iflytek', 'sparkdesk'] },
  {
    name: 'Tencent',
    icon: 'Hunyuan.Color',
    keywords: ['tencent', 'hunyuan'],
    pattern: /(?:^|[/.:])hy\d*(?=$|[-_.:])/,
  },
  { name: 'Baichuan', icon: 'Baichuan.Color', keywords: ['baichuan'] },
  { name: 'InternLM', icon: 'InternLM.Color', keywords: ['internlm'] },
  { name: 'StepFun', icon: 'Stepfun', keywords: ['stepfun', 'step-'] },
  { name: 'MiMo', icon: 'XiaomiMiMo', keywords: ['xiaomi', 'mimo-'] },
  {
    name: 'Mistral',
    icon: 'Mistral.Color',
    keywords: [
      'mistral',
      'mixtral',
      'codestral',
      'ministral',
      'pixtral',
      'magistral',
    ],
  },
  { name: 'Meta', icon: 'Meta.Color', keywords: ['meta-llama', 'llama-', 'llama2', 'llama3'] },
  {
    name: 'Cohere',
    icon: 'Cohere.Color',
    keywords: ['cohere', 'command-', 'c4ai-aya', 'aya-'],
    pattern: /(?:^|[/.:])command$/,
  },
  { name: 'Jina', icon: 'Jina', keywords: ['jinaai', 'jina-'] },
  { name: 'BAAI', icon: 'BAAI', keywords: ['baai/', 'bge-'] },
  { name: 'Black Forest Labs', icon: 'Bfl.Color', keywords: ['black-forest-labs', 'flux.'] },
  {
    name: 'Microsoft',
    icon: 'Microsoft.Color',
    keywords: ['microsoft/'],
    pattern: /(?:^|[/.:])phi(?=$|[-._])/,
  },
  {
    name: 'Amazon',
    icon: 'Aws.Color',
    keywords: ['amazon/', 'amazon.', 'nova-', 'titan-'],
  },
  { name: 'AI21 Labs', icon: 'Ai21.Color', keywords: ['ai21', 'jamba'] },
  {
    name: 'Stability AI',
    icon: 'Stability.Color',
    keywords: ['stabilityai', 'stable-diffusion', 'stable-image', 'sdxl-'],
  },
  { name: 'Nous Research', icon: 'NousResearch', keywords: ['nousresearch', 'hermes-'] },
  { name: '360 AI', icon: 'Ai360.Color', keywords: ['360gpt', '360zhinao'] },
  { name: 'Midjourney', icon: 'Midjourney', keywords: ['midjourney', 'mj_', 'mj-', 'swap_face'] },
  { name: 'Kling', icon: 'Kling.Color', keywords: ['kling'] },
  { name: 'Vidu', icon: 'Vidu', keywords: ['vidu'] },
  { name: 'Suno', icon: 'Suno', keywords: ['suno'] },
  { name: 'Jimeng', icon: 'Jimeng.Color', keywords: ['jimeng'] },
]

export function getModelCategory(modelName: string): string {
  const normalizedName = modelName.trim().toLowerCase()

  for (const rule of MODEL_CATEGORY_RULES) {
    if (
      rule.keywords?.some((keyword) => normalizedName.includes(keyword)) ||
      rule.pattern?.test(normalizedName)
    ) {
      return rule.name
    }
  }

  return 'Other'
}

export function categorizeModels(
  models: readonly string[]
): Record<string, string[]> {
  const categories: Record<string, string[]> = {}

  for (const model of models) {
    const category = getModelCategory(model)
    categories[category] ??= []
    categories[category].push(model)
  }

  return categories
}

/**
 * Vendor icon lookup derived from the category rules. Categories without an
 * `icon` (Wan, MiniCPM-family, Other) intentionally fall through to the
 * first-letter placeholder in the UI.
 */
export const CATEGORY_ICON_KEYS: Readonly<Record<string, string>> =
  Object.fromEntries(
    MODEL_CATEGORY_RULES.flatMap((rule) =>
      rule.icon ? [[rule.name, rule.icon] as const] : [],
    ),
  )
