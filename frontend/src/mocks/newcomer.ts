import { isMockNewcomer } from './mockConfig'

// ?mockData=newcomer (see mockConfig.ts): a fresh install. Each data set is
// emptied where it is defined (search for isNewcomer).
export const isNewcomer = isMockNewcomer()
