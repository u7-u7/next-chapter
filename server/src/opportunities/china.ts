import { readFileSync } from 'node:fs'

// Mainland parent/child relations use the vendored 2023 PCA snapshot (see assets/geography/SOURCE.json).
// The aliases below supplement its Chinese names with source spellings and Hong Kong/Macao/Taiwan cities.
const cityRows = `北京:Beijing 上海:Shanghai 天津:Tianjin 重庆:Chongqing 香港:HongKong,HongKongChina,HongKongIsland,NewTerritories,Kowloon 澳门:Macao,Macau 台北:Taipei,TaipeiCity 新北:NewTaipei,NewTaipeiCity 桃园:Taoyuan 台中:Taichung 台南:Tainan 高雄:Kaohsiung 新竹:Hsinchu 基隆:Keelung 嘉义:Chiayi
石家庄:Shijiazhuang 唐山:Tangshan 秦皇岛:Qinhuangdao 邯郸:Handan 邢台:Xingtai 保定:Baoding 张家口:Zhangjiakou 承德:Chengde 沧州:Cangzhou 廊坊:Langfang 衡水:Hengshui 雄安:Xiongan,XionganNewArea
太原:Taiyuan 大同:Datong 阳泉:Yangquan 长治:Changzhi 晋城:Jincheng 朔州:Shuozhou 晋中:Jinzhong 运城:Yuncheng 忻州:Xinzhou 临汾:Linfen 吕梁:Lvliang,Luliang
呼和浩特:Hohhot,Huhehot 包头:Baotou 乌海:Wuhai 赤峰:Chifeng 通辽:Tongliao 鄂尔多斯:Ordos,Eerduosi 呼伦贝尔:Hulunbuir 巴彦淖尔:Bayannur 乌兰察布:Ulanqab 兴安盟:Hinggan 锡林郭勒盟:XilinGol 阿拉善盟:Alxa
沈阳:Shenyang 大连:Dalian 鞍山:Anshan 抚顺:Fushun 本溪:Benxi 丹东:Dandong 锦州:Jinzhou 营口:Yingkou 阜新:Fuxin 辽阳:Liaoyang 盘锦:Panjin 铁岭:Tieling 朝阳:Chaoyang 葫芦岛:Huludao
长春:Changchun 吉林:Jilin 四平:Siping 辽源:Liaoyuan 通化:Tonghua 白山:Baishan 松原:Songyuan 白城:Baicheng 延边:Yanbian
哈尔滨:Harbin 齐齐哈尔:Qiqihar 鸡西:Jixi 鹤岗:Hegang 双鸭山:Shuangyashan 大庆:Daqing 伊春:YichunHeilongjiang 佳木斯:Jiamusi 七台河:Qitaihe 牡丹江:Mudanjiang 黑河:Heihe 绥化:Suihua 大兴安岭:Daxinganling
南京:Nanjing 无锡:Wuxi 徐州:Xuzhou 常州:Changzhou 苏州:SuzhouJiangsu 南通:Nantong 连云港:Lianyungang 淮安:Huaian 盐城:Yancheng 扬州:Yangzhou 镇江:Zhenjiang 泰州:TaizhouJiangsu 宿迁:Suqian
杭州:Hangzhou 宁波:Ningbo 温州:Wenzhou 嘉兴:Jiaxing 湖州:Huzhou 绍兴:Shaoxing 金华:Jinhua 衢州:Quzhou 舟山:Zhoushan 台州:TaizhouZhejiang 丽水:Lishui
合肥:Hefei 芜湖:Wuhu 蚌埠:Bengbu 淮南:Huainan 马鞍山:Maanshan 淮北:Huaibei 铜陵:Tongling 安庆:Anqing 黄山:Huangshan 滁州:Chuzhou 阜阳:Fuyang 宿州:SuzhouAnhui 六安:Luan,Liuan 亳州:Bozhou 池州:Chizhou 宣城:Xuancheng
福州:FuzhouFujian 厦门:Xiamen 莆田:Putian 三明:Sanming 泉州:Quanzhou 漳州:Zhangzhou 南平:Nanping 龙岩:Longyan 宁德:Ningde
南昌:Nanchang 景德镇:Jingdezhen 萍乡:Pingxiang 九江:Jiujiang 新余:Xinyu 鹰潭:Yingtan 赣州:Ganzhou 吉安:Jian 宜春:YichunJiangxi 抚州:FuzhouJiangxi 上饶:Shangrao
济南:Jinan 青岛:Qingdao 淄博:Zibo 枣庄:Zaozhuang 东营:Dongying 烟台:Yantai 潍坊:Weifang 济宁:Jining 泰安:Taian 威海:Weihai 日照:Rizhao 临沂:Linyi 德州:Dezhou 聊城:Liaocheng 滨州:Binzhou 菏泽:Heze
郑州:Zhengzhou 开封:Kaifeng 洛阳:Luoyang 平顶山:Pingdingshan 安阳:Anyang 鹤壁:Hebi 新乡:Xinxiang 焦作:Jiaozuo 濮阳:Puyang 许昌:Xuchang 漯河:Luohe 三门峡:Sanmenxia 南阳:Nanyang 商丘:Shangqiu 信阳:Xinyang 周口:Zhoukou 驻马店:Zhumadian 济源:Jiyuan
武汉:Wuhan 黄石:Huangshi 十堰:Shiyan 宜昌:Yichang 襄阳:Xiangyang 鄂州:Ezhou 荆门:Jingmen 孝感:Xiaogan 荆州:Jingzhou 黄冈:Huanggang 咸宁:Xianning 随州:Suizhou 恩施:Enshi,EnshiTujiaMiaoAutonomousPrefecture 仙桃:Xiantao 潜江:Qianjiang 天门:Tianmen
长沙:Changsha 株洲:Zhuzhou 湘潭:Xiangtan 衡阳:Hengyang 邵阳:Shaoyang 岳阳:Yueyang 常德:Changde 张家界:Zhangjiajie 益阳:Yiyang 郴州:Chenzhou 永州:Yongzhou 怀化:Huaihua 娄底:Loudi 湘西:Xiangxi
广州:Guangzhou 深圳:Shenzhen 珠海:Zhuhai 汕头:Shantou 佛山:Foshan 韶关:Shaoguan 湛江:Zhanjiang 肇庆:Zhaoqing 江门:Jiangmen 茂名:Maoming 惠州:Huizhou 梅州:Meizhou 汕尾:Shanwei 河源:Heyuan 阳江:Yangjiang 清远:Qingyuan 东莞:Dongguan 中山:Zhongshan 潮州:Chaozhou 揭阳:Jieyang 云浮:Yunfu
南宁:Nanning 柳州:Liuzhou 桂林:Guilin 梧州:Wuzhou 北海:Beihai 防城港:Fangchenggang 钦州:Qinzhou 贵港:Guigang 玉林:YulinGuangxi 百色:Baise 贺州:Hezhou 河池:Hechi 来宾:Laibin 崇左:Chongzuo
海口:Haikou 三亚:Sanya 儋州:Danzhou 三沙:Sansha 琼海:Qionghai 文昌:Wenchang 万宁:Wanning 东方:Dongfang 五指山:Wuzhishan
成都:Chengdu 自贡:Zigong 攀枝花:Panzhihua 泸州:Luzhou 德阳:Deyang 绵阳:Mianyang 广元:Guangyuan 遂宁:Suining 内江:Neijiang 乐山:Leshan 南充:Nanchong 眉山:Meishan 宜宾:Yibin 广安:Guangan 达州:Dazhou 雅安:Yaan 巴中:Bazhong 资阳:Ziyang 凉山:Liangshan,LiangshanYiAutonomousPrefecture 阿坝:Aba 甘孜:Garze,Ganzi
贵阳:Guiyang 六盘水:Liupanshui 遵义:Zunyi 安顺:Anshun 毕节:Bijie 铜仁:Tongren 黔西南:Qianxinan 黔东南:Qiandongnan 黔南:Qiannan
昆明:Kunming 曲靖:Qujing 玉溪:Yuxi 保山:Baoshan 昭通:Zhaotong 丽江:Lijiang 普洱:Puer 临沧:Lincang 大理:Dali 楚雄:Chuxiong 红河:Honghe 文山:Wenshan 西双版纳:Xishuangbanna 德宏:Dehong 怒江:Nujiang 迪庆:Diqing
拉萨:Lhasa 日喀则:Shigatse,Rikaze 昌都:Chamdo,Changdu 林芝:Nyingchi,Linzhi 山南:Shannan 那曲:Nagqu,Naqu 阿里:Ngari,Ali
西安:Xian 咸阳:Xianyang 铜川:Tongchuan 宝鸡:Baoji 渭南:Weinan 延安:Yanan 汉中:Hanzhong 榆林:YulinShaanxi 安康:Ankang 商洛:Shangluo
兰州:Lanzhou 嘉峪关:Jiayuguan 金昌:Jinchang 白银:Baiyin 天水:Tianshui 武威:Wuwei 张掖:Zhangye 平凉:Pingliang 酒泉:Jiuquan 庆阳:Qingyang 定西:Dingxi 陇南:Longnan 临夏:Linxia 甘南:Gannan
西宁:Xining 海东:Haidong 海北:Haibei 黄南:Huangnan 海南州:HainanPrefecture 果洛:Golog,Guoluo 玉树:Yushu 海西:Haixi
银川:Yinchuan 石嘴山:Shizuishan 吴忠:Wuzhong 固原:Guyuan 中卫:Zhongwei
乌鲁木齐:Urumqi 克拉玛依:Karamay 吐鲁番:Turpan 哈密:Hami 昌吉:Changji,ChangjiHuiAutonomousPrefecture 博尔塔拉:Bortala 巴音郭楞:Bayingolin 阿克苏:Aksu 克孜勒苏:Kizilsu 喀什:Kashgar 和田:Hotan 伊犁:Ili 塔城:Tacheng 阿勒泰:Altay 石河子:Shihezi 阿拉尔:Aral 图木舒克:Tumxuk 五家渠:Wujiaqu 北屯:Beitun 铁门关:Tiemenguan 双河:Shuanghe 可克达拉:Kokdala 昆玉:Kunyu 胡杨河:Huyanghe
昆山:Kunshan 太仓:Taicang 常熟:Changshu 张家港:Zhangjiagang 江阴:Jiangyin 宜兴:Yixing 义乌:Yiwu 海宁:Haining 慈溪:Cixi 余姚:Yuyao 晋江:Jinjiang 石狮:Shishi 南安:Nanan 乐清:Yueqing 瑞安:Ruian 温岭:Wenling 临海:Linhai 玉环:Yuhuan 荣成:Rongcheng 胶州:Jiaozhou 彭州:Pengzhou 都江堰:Dujiangyan 简阳:Jianyang 库尔勒:Korla 满洲里:Manzhouli 延吉:Yanji`
const key = (value: string) => value.toLowerCase().replace(/[\s'’().-]/g, '')
interface City { province: string; city: string }
interface Place { provinces: string[]; cities: City[]; counties: City[]; descriptor?: boolean; address?: boolean }
type DivisionData = Record<string, Record<string, string[]>>
const pca = JSON.parse(readFileSync(new URL('../../assets/geography/china-pca.json', import.meta.url), 'utf8')) as DivisionData
const provinces = new Map<string, string>()
const cityIndex = new Map<string, City[]>()
const countyIndex = new Map<string, City[]>()
const districtAliasKeys = new Set<string>()
const prefixNames = new Set<string>()
const legacyNames = cityRows.trim().split(/\s+/).map(row => row.split(':')[0] ?? '').sort((a, b) => b.length - a.length)
const municipalities = new Set(['北京市', '上海市', '天津市', '重庆市'])
const provinceShort = (name: string) => name.replace(/省$|市$|壮族自治区$|回族自治区$|维吾尔自治区$|自治区$/, '')
const cityIdentity = (city: City) => `${city.province}:${city.city}`
function uniqueCities(cities: City[]) { return [...new Map(cities.map(city => [cityIdentity(city), city])).values()] }
function addCity(index: Map<string, City[]>, name: string, city: City) {
  const normalized = key(name)
  index.set(normalized, uniqueCities([...(index.get(normalized) ?? []), city]))
}
function cityDisplay(name: string) {
  return legacyNames.find(legacy => name === legacy || name.startsWith(`${legacy}市`) || /自治州$|地区$|盟$/.test(name) && name.startsWith(legacy)) ?? name.replace(/市$/, '')
}
function addDivisionName(index: Map<string, City[]>, name: string, city: City, shortName?: string) {
  addCity(index, name, city); prefixNames.add(name)
  if (shortName && shortName !== name) { addCity(index, shortName, city); prefixNames.add(shortName) }
}
for (const [province, divisions] of Object.entries(pca)) {
  for (const name of [province, provinceShort(province)]) { provinces.set(key(name), province); prefixNames.add(name) }
  for (const [rawCity, counties] of Object.entries(divisions)) {
    const directCounties = /直辖县级行政区划/.test(rawCity)
    for (const county of counties) {
      const name = municipalities.has(province) ? province : directCounties ? county : rawCity
      const city = { province, city: cityDisplay(name) }
      if (!directCounties) addDivisionName(cityIndex, name, city, city.city)
      else addDivisionName(cityIndex, county, city, city.city)
      // County-level cities are grouped with their prefecture; their official parent is never guessed from a suffix.
      addDivisionName(countyIndex, county, city, county.endsWith('市') ? county.slice(0, -1) : undefined)
    }
  }
}
const englishProvinces = ['Hebei', 'Shanxi', 'InnerMongolia', 'Liaoning', 'Jilin', 'Heilongjiang', 'Jiangsu', 'Zhejiang', 'Anhui', 'Fujian', 'Jiangxi', 'Shandong', 'Henan', 'Hubei', 'Hunan', 'Guangdong', 'Guangxi', 'Hainan', 'Sichuan', 'Guizhou', 'Yunnan', 'Tibet', 'Shaanxi', 'Gansu', 'Qinghai', 'Ningxia', 'Xinjiang']
const chineseProvinces = ['河北省', '山西省', '内蒙古自治区', '辽宁省', '吉林省', '黑龙江省', '江苏省', '浙江省', '安徽省', '福建省', '江西省', '山东省', '河南省', '湖北省', '湖南省', '广东省', '广西壮族自治区', '海南省', '四川省', '贵州省', '云南省', '西藏自治区', '陕西省', '甘肃省', '青海省', '宁夏回族自治区', '新疆维吾尔自治区']
englishProvinces.forEach((name, i) => { const province = chineseProvinces[i]; if (province) provinces.set(key(name), province) })
for (const row of cityRows.trim().split(/\s+/)) {
  const [name, rawAliases] = row.split(':')
  if (!name) continue
  let targets = cityIndex.get(key(name)) ?? countyIndex.get(key(name)) ?? []
  if (!targets.length && ['香港', '澳门', '台北', '新北', '桃园', '台中', '台南', '高雄', '新竹', '基隆', '嘉义', '雄安', '海南州'].includes(name)) {
    targets = [{ province: name === '香港' ? '香港特别行政区' : name === '澳门' ? '澳门特别行政区' : name === '雄安' ? '河北省' : name === '海南州' ? '青海省' : '台湾省', city: name }]
  }
  for (const target of targets) {
    for (const alias of [name, `${name}市`, ...(rawAliases?.split(',') ?? [])]) addCity(cityIndex, alias, target)
  }
}
for (const [alias, names] of Object.entries({ suzhou: ['苏州', '宿州'], taizhou: ['泰州', '台州'], fuzhou: ['福州', '抚州'], yichun: ['伊春', '宜春'], yulin: ['榆林', '玉林'] })) {
  for (const name of names) for (const city of cityIndex.get(key(name)) ?? []) addCity(cityIndex, alias, city)
}
for (const name of ['香港特别行政区', '中国香港']) for (const city of cityIndex.get('香港') ?? []) addCity(cityIndex, name, city)
for (const name of ['澳门特别行政区', '中国澳门']) for (const city of cityIndex.get('澳门') ?? []) addCity(cityIndex, name, city)
// These source spellings name actual PCA counties. Context still resolves duplicate district names.
const districtAliases = JSON.parse(readFileSync(new URL('../../assets/geography/district-aliases.json', import.meta.url), 'utf8')) as Record<string, string>
for (const [alias, name] of Object.entries(districtAliases)) {
  districtAliasKeys.add(key(alias))
  for (const city of countyIndex.get(key(name)) ?? []) addCity(countyIndex, alias, city)
}
const descriptors = new Set(['中国', '中国大陆', '中华人民共和国', '全国', '国内', '远程', '不限', '工作地点不限', '全国各地', 'china', 'mainlandchina', 'remote', '台湾', '台湾省', '中国台湾', 'taiwan', '市辖区', '县'].map(key))
const domesticCountries = new Set(['CN', 'CHN', 'CHINA', '中国', '中华人民共和国', '中国大陆', 'HK', 'HKG', 'HONG KONG', '香港', 'MO', 'MAC', 'MACAU', 'MACAO', '澳门', 'TW', 'TWN', 'TAIWAN', '台湾'])
const foreignPlaces = /美国|新加坡|日本|英国|德国|法国|加拿大|澳大利亚|马来西亚|泰国|越南|印度|印尼|印度尼西亚|菲律宾|墨西哥|巴西|俄罗斯|韩国|迪拜|伦敦|东京|帕罗奥多|国外|海外|全球|外派|singapore|san\s*(?:jose|francisco)|united\s*states|london|tokyo|berlin|dubai|seattle|vancouver|sydney|bangkok|jakarta|kuala\s*lumpur|manila/i
const prefixPattern = new RegExp(`^(?:${[...prefixNames].sort((a, b) => b.length - a.length).map(name => name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`)

function exactPlace(value: string): Place | undefined {
  const normalized = key(value), province = provinces.get(normalized)
  const cities = cityIndex.get(normalized) ?? cityIndex.get(normalized.replace(/city$/, '')) ?? []
  // A short province name such as 吉林 is not proof of its same-named city.
  if (province && !municipalities.has(province)) return { provinces: [province], cities: [], counties: [] }
  const counties = countyIndex.get(normalized) ?? []
  if (districtAliasKeys.has(normalized)) return { provinces: [], cities: [], counties: uniqueCities([...cities, ...counties]) }
  if (cities.length || counties.length) return { provinces: [], cities, counties: cities.length ? [] : counties }
  if (descriptors.has(normalized)) return { provinces: [], cities: [], counties: [], descriptor: true }
  return undefined
}
function parseComponent(value: string): Place[] | undefined {
  const exact = exactPlace(value)
  if (exact) return [exact]
  const places: Place[] = []
  let remaining = value.trim().replace(/^中国[-\s]*/, '')
  while (remaining) {
    const prefix = prefixPattern.exec(remaining)?.[0]
    if (!prefix) {
      // A bounded street/building suffix is accepted only after an actual administrative name.
      if (/^[\p{Script=Han}\d\sＡ-ＺA-Z#号栋座室（）()·.-]+$/u.test(remaining) && /路|街|道|巷|号|大厦|园区|产业园|科技园|广场|中心|开发区|高新区|合作区/.test(remaining)) {
        places.push({ provinces: [], cities: [], counties: [], address: true }); return places
      }
      return undefined
    }
    const place = exactPlace(prefix)
    if (!place) return undefined
    places.push(place); remaining = remaining.slice(prefix.length).replace(/^[-－—\s]+/, '')
  }
  return places.length ? places : undefined
}
function groupLocation(value: string): { valid: boolean; cities: string[] } {
  const components = value.split(/[,，·•>/]+|(?<=[\p{Script=Han}])[-－—](?=[\p{Script=Han}])/u).map(part => part.trim()).filter(Boolean)
  const parsed = components.map(parseComponent)
  if (parsed.some(parts => !parts)) return { valid: false, cities: [] }
  const places = parsed.flatMap(parts => parts ?? [])
  const provinceContext = new Set(places.flatMap(place => place.provinces))
  const withinProvince = (cities: City[]) => provinceContext.size ? cities.filter(city => provinceContext.has(city.province)) : cities
  const explicitCities = places.filter(place => place.cities.length).map(place => withinProvince(place.cities))
  if (explicitCities.some(cities => !cities.length)) return { valid: false, cities: [] }
  const cityContext = new Set(explicitCities.filter(cities => cities.length === 1).flatMap(cities => cities.map(cityIdentity)))
  const resolved: City[] = explicitCities.filter(cities => cities.length === 1).flat()
  for (const place of places) {
    if (!place.counties.length) continue
    let candidates = withinProvince(place.counties)
    if (cityContext.size) candidates = candidates.filter(city => cityContext.has(cityIdentity(city)))
    candidates = uniqueCities(candidates)
    if (!candidates.length) return { valid: false, cities: [] }
    if (candidates.length === 1) resolved.push(...candidates)
  }
  if (places.some(place => place.address) && !resolved.length && !provinceContext.size) return { valid: false, cities: [] }
  return { valid: places.length > 0, cities: [...new Set(resolved.map(city => city.city))] }
}

export interface ChinaLocation { eligible: boolean; cities: string[] }
const projectionCache = new Map<string, ChinaLocation>()
export function chinaLocation(country: string, locations: string[]): ChinaLocation {
  const cacheKey = JSON.stringify([country, locations]), cached = projectionCache.get(cacheKey)
  if (cached) return { eligible: cached.eligible, cities: [...cached.cities] }
  const result = classifyLocation(country, locations)
  if (projectionCache.size >= 30000) { const oldest = projectionCache.keys().next().value; if (oldest !== undefined) projectionCache.delete(oldest) }
  projectionCache.set(cacheKey, result)
  return { eligible: result.eligible, cities: [...result.cities] }
}
function classifyLocation(country: string, locations: string[]): ChinaLocation {
  const normalizedCountry = country.trim().toUpperCase()
  if (normalizedCountry && !domesticCountries.has(normalizedCountry) || foreignPlaces.test(locations.join(';'))) return { eligible: false, cities: [] }
  // Some boards configure CN for the entire tenant. An empty or remote-only work location cannot confirm it.
  if (!locations.some(value => value.split(/[,，;；、|/\n]+/).some(part => part.trim() && !/^(?:远程|remote|不限|工作地点不限|市辖区|县)$/i.test(part.trim())))) return { eligible: false, cities: [] }
  const addresses = locations.flatMap(value => value.split(/[;；、|\n]+/)).flatMap(value =>
    /[·•]|[\p{Script=Han}][-－—][\p{Script=Han}]/u.test(value) ? value.split(/[,，]/) : [value])
  const groups = addresses.map(value => value.trim()).filter(Boolean).map(groupLocation)
  if (groups.some(group => !group.valid)) return { eligible: false, cities: [] }
  const cities = [...new Set(groups.flatMap(group => group.cities))].sort((a, b) => a.localeCompare(b, 'zh-CN'))
  return { eligible: cities.length > 0 || !!normalizedCountry, cities }
}
export const chinaScopeSql = (alias = 'o') => `${alias}.china_eligible=TRUE`
